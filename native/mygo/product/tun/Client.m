#import "product/tun/Protocol.h"
#import <fcntl.h>
#import <os/lock.h>
#import <unistd.h>

@interface YYTunnelCallState : NSObject {
 @public
  os_unfair_lock _lock;
  BOOL _completed;
  NSString *_result;
  dispatch_semaphore_t _done;
}
- (BOOL)finishWithMessage:(NSString *)message;
- (NSString *)waitWithTimeoutNanoseconds:(uint64_t)timeoutNs
                          timeoutMessage:(NSString *)timeoutMessage;
@end

@implementation YYTunnelCallState
- (instancetype)init {
  if ((self = [super init])) {
    _lock = OS_UNFAIR_LOCK_INIT;
    _done = dispatch_semaphore_create(0);
  }
  return self;
}
- (BOOL)finishWithMessage:(NSString *)message {
  BOOL won = NO;
  os_unfair_lock_lock(&_lock);
  if (!_completed) {
    _completed = YES;
    _result = [message copy];
    won = YES;
  }
  os_unfair_lock_unlock(&_lock);
  if (won) {
    dispatch_semaphore_signal(_done);
  }
  return won;
}
- (NSString *)waitWithTimeoutNanoseconds:(uint64_t)timeoutNs
                          timeoutMessage:(NSString *)timeoutMessage {
  dispatch_time_t deadline = dispatch_time(DISPATCH_TIME_NOW, (int64_t)timeoutNs);
  if (dispatch_semaphore_wait(_done, deadline) != 0) {
    [self finishWithMessage:timeoutMessage];
  }
  os_unfair_lock_lock(&_lock);
  NSString *out = _result;
  os_unfair_lock_unlock(&_lock);
  return out;
}
@end

static os_unfair_lock gClientLock = OS_UNFAIR_LOCK_INIT;
static NSXPCConnection *gConnection = nil;
static YYTunnelCallState *gPendingCall = nil;
static int gLivenessWriteFd = -1;

static void YYCloseLivenessLocked(void) {
  if (gLivenessWriteFd >= 0) {
    close(gLivenessWriteFd);
    gLivenessWriteFd = -1;
  }
}

void YYTunnelClose(void) {
  @autoreleasepool {
    NSXPCConnection *conn = nil;
    YYTunnelCallState *pending = nil;
    os_unfair_lock_lock(&gClientLock);
    conn = gConnection;
    gConnection = nil;
    YYCloseLivenessLocked();
    pending = gPendingCall;
    gPendingCall = nil;
    os_unfair_lock_unlock(&gClientLock);
    if (pending) {
      [pending finishWithMessage:@"TUN 服务已关闭"];
    }
    [conn invalidate];
  }
}

const char *YYHostHash(void) {
  @autoreleasepool {
    SecCodeRef code = NULL;
    CFDictionaryRef details = NULL;
    if (SecCodeCopySelf(kSecCSDefaultFlags, &code) != errSecSuccess)
      return NULL;
    OSStatus result = SecCodeCopySigningInformation(code, kSecCSSigningInformation, &details);
    CFRelease(code);
    if (result != errSecSuccess || !details) return NULL;
    NSDictionary *info = CFBridgingRelease(details);
    NSData *unique = info[(__bridge NSString *)kSecCodeInfoUnique];
    if (unique.length != 20 || ![info[(__bridge NSString *)kSecCodeInfoIdentifier] isEqual:YYHost]) return NULL;
    NSMutableString *hash = [NSMutableString string];
    const uint8_t *bytes = unique.bytes;
    for (NSUInteger i = 0; i < unique.length; i++) [hash appendFormat:@"%02x", bytes[i]];
    return strdup(hash.UTF8String);
  }
}

const char *YYTunnelCall(const char *operation, int mixedPort, int dnsPort,
                         int childPid, const char *label, const char *hash) {
  @autoreleasepool {
    NSString *op = [NSString stringWithUTF8String:operation];
    BOOL isStart = [op isEqual:@"start"];
    BOOL isStop = [op isEqual:@"stop"];
    BOOL isStatus = [op isEqual:@"status"];
    BOOL isProbe = [op isEqual:@"probe"];
    BOOL isUpdate = [op hasPrefix:@"successor:"];
    if (!isStart && !isStop && !isStatus && !isProbe && !isUpdate) {
      return strdup("不支持的 TUN 操作");
    }

    NSXPCConnection *conn = nil;
    os_unfair_lock_lock(&gClientLock);
    conn = gConnection;
    if (isStop && !conn) {
      YYCloseLivenessLocked();
      os_unfair_lock_unlock(&gClientLock);
      return NULL;
    }
    os_unfair_lock_unlock(&gClientLock);

    if (!conn) {
      NSString *requirement = YYRequirement(YYService, [NSString stringWithUTF8String:hash]);
      if (!requirement) return strdup("无法校验 TUN 服务");
      NSXPCConnection *created = [[NSXPCConnection alloc]
          initWithMachServiceName:[NSString stringWithUTF8String:label]
                          options:NSXPCConnectionPrivileged];
      created.remoteObjectInterface =
          [NSXPCInterface interfaceWithProtocol:@protocol(YYTunnel)];
      [created setCodeSigningRequirement:requirement];
      __weak NSXPCConnection *weakConn = created;
      created.invalidationHandler = ^{
        YYTunnelCallState *pending = nil;
        os_unfair_lock_lock(&gClientLock);
        if (gConnection == weakConn) {
          gConnection = nil;
          YYCloseLivenessLocked();
          pending = gPendingCall;
          gPendingCall = nil;
        }
        os_unfair_lock_unlock(&gClientLock);
        if (pending) {
          [pending finishWithMessage:@"已授权的 TUN 服务连接中断"];
        }
      };
      created.interruptionHandler = ^{
        NSXPCConnection *toInvalidate = nil;
        YYTunnelCallState *pending = nil;
        os_unfair_lock_lock(&gClientLock);
        if (gConnection == weakConn) {
          toInvalidate = gConnection;
          gConnection = nil;
          YYCloseLivenessLocked();
          pending = gPendingCall;
          gPendingCall = nil;
        }
        os_unfair_lock_unlock(&gClientLock);
        if (pending) {
          [pending finishWithMessage:@"已授权的 TUN 服务连接中断"];
        }
        [toInvalidate invalidate];
      };
      [created resume];
      os_unfair_lock_lock(&gClientLock);
      if (gConnection == nil) {
        gConnection = created;
        conn = created;
        created = nil;
      } else {
        conn = gConnection;
      }
      os_unfair_lock_unlock(&gClientLock);
      if (created) {
        [created invalidate];
      }
    }

    NSFileHandle *pipeReadHandle = nil;
    int newWriteFd = -1;
    if (isStart) {
      int fds[2] = {-1, -1};
      if (pipe(fds) != 0) {
        return strdup("无法建立 TUN 存活监测通道");
      }
      fcntl(fds[0], F_SETFD, FD_CLOEXEC);
      fcntl(fds[1], F_SETFD, FD_CLOEXEC);
      pipeReadHandle = [[NSFileHandle alloc] initWithFileDescriptor:fds[0] closeOnDealloc:YES];
      newWriteFd = fds[1];
    }

    YYTunnelCallState *state = [YYTunnelCallState new];
    os_unfair_lock_lock(&gClientLock);
    if (gConnection != conn) {
      os_unfair_lock_unlock(&gClientLock);
      if (newWriteFd >= 0) close(newWriteFd);
      return strdup("无法连接已授权的 TUN 服务");
    }
    if (isStart) {
      YYCloseLivenessLocked();
      gLivenessWriteFd = newWriteFd;
    }
    gPendingCall = state;
    os_unfair_lock_unlock(&gClientLock);

    id<YYTunnel> remote =
        [conn remoteObjectProxyWithErrorHandler:^(NSError *error) {
          [state finishWithMessage:@"无法连接已授权的 TUN 服务"];
        }];
    void (^reply)(NSString *) = ^(NSString *text) {
      [state finishWithMessage:text ?: @"TUN 服务未返回有效结果"];
    };
    if (isStart) {
      [remote start:mixedPort
            dnsPort:dnsPort
           childPid:childPid
       livenessPipe:pipeReadHandle
              reply:reply];
    } else if (isUpdate) {
      [remote approveSuccessor:[op substringFromIndex:10] reply:reply];
    } else if (isProbe) {
      [remote probe:reply];
    } else if (isStatus) {
      [remote status:reply];
    } else {
      [remote stop:reply];
    }

    NSString *message = [state waitWithTimeoutNanoseconds:((isProbe || isUpdate) ? 2ULL : 20ULL) * NSEC_PER_SEC
                                           timeoutMessage:@"TUN 服务响应超时"];

    NSXPCConnection *toInvalidate = nil;
    os_unfair_lock_lock(&gClientLock);
    if (gPendingCall == state) {
      gPendingCall = nil;
    }
    // A read-only probe must not sacrifice a working relay on timeout.
    if (gConnection == conn && (!isProbe || gLivenessWriteFd < 0)) {
      if (isStop || message.length > 0) {
        YYCloseLivenessLocked();
      }
      if (message.length > 0) {
        toInvalidate = gConnection;
        gConnection = nil;
      }
    }
    os_unfair_lock_unlock(&gClientLock);

    if (toInvalidate) {
      [toInvalidate invalidate];
    }
    return message.length ? strdup(message.UTF8String) : NULL;
  }
}
