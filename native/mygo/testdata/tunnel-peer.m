#import "product/tun/Client.m"

@interface Probe : NSObject <NSXPCListenerDelegate, YYTunnel>
@property(nonatomic, copy) NSString *requirement;
@property(nonatomic) int lastMixedPort;
@property(nonatomic) int lastDnsPort;
@property(nonatomic) int lastChildPid;
@property(nonatomic) BOOL sawPipe;
@end
@implementation Probe
- (BOOL)listener:(NSXPCListener *)listener
    shouldAcceptNewConnection:(NSXPCConnection *)conn {
  [conn setCodeSigningRequirement:self.requirement];
  conn.exportedInterface = [NSXPCInterface interfaceWithProtocol:@protocol(YYTunnel)];
  conn.exportedObject = self;
  [conn resume];
  return YES;
}
- (void)status:(void (^)(NSString *))reply {
  reply(@"accepted");
}
- (void)start:(int)mixedPort
      dnsPort:(int)dnsPort
     childPid:(int)childPid
 livenessPipe:(NSFileHandle *)livenessPipe
        reply:(void (^)(NSString *))reply {
  self.lastMixedPort = mixedPort;
  self.lastDnsPort = dnsPort;
  self.lastChildPid = childPid;
  self.sawPipe = (livenessPipe != nil && livenessPipe.fileDescriptor >= 0);
  reply(@"");
}
- (void)stop:(void (^)(NSString *))reply {
  reply(@"");
}
@end

static BOOL probe(NSString *host, NSString *service, BOOL testStart) {
  NSXPCListener *listener = [NSXPCListener anonymousListener];
  Probe *delegate = [Probe new];
  delegate.requirement = YYRequirement(YYHost, host);
  [listener setConnectionCodeSigningRequirement:delegate.requirement];
  listener.delegate = delegate;
  [listener resume];
  NSXPCConnection *conn = [[NSXPCConnection alloc] initWithListenerEndpoint:listener.endpoint];
  conn.remoteObjectInterface = [NSXPCInterface interfaceWithProtocol:@protocol(YYTunnel)];
  [conn setCodeSigningRequirement:YYRequirement(YYHost, service)];
  [conn resume];
  YYTunnelCallState *state = [YYTunnelCallState new];
  id<YYTunnel> remote = [conn remoteObjectProxyWithErrorHandler:^(NSError *e) {
    [state finishWithMessage:@"error"];
  }];
  int fds[2] = {-1, -1};
  if (testStart) {
    if (pipe(fds) != 0) exit(6);
    NSFileHandle *readHandle = [[NSFileHandle alloc] initWithFileDescriptor:fds[0] closeOnDealloc:YES];
    [remote start:20001
          dnsPort:20002
         childPid:12345
     livenessPipe:readHandle
            reply:^(NSString *message) {
              [state finishWithMessage:(message.length == 0 ? @"accepted" : message)];
            }];
  } else {
    [remote status:^(NSString *message) {
      [state finishWithMessage:message ?: @""];
    }];
  }
  NSString *reply = [state waitWithTimeoutNanoseconds:3ULL * NSEC_PER_SEC
                                       timeoutMessage:@"timeout"];
  if (fds[1] >= 0) close(fds[1]);
  [conn invalidate];
  [listener invalidate];
  if (![reply isEqual:@"accepted"]) return NO;
  if (testStart) {
    return delegate.lastMixedPort == 20001 && delegate.lastDnsPort == 20002 &&
           delegate.lastChildPid == 12345 && delegate.sawPipe;
  }
  return YES;
}

static BOOL testCallStateTimeoutRace(void) {
  YYTunnelCallState *state = [YYTunnelCallState new];
  dispatch_queue_t q = dispatch_get_global_queue(DISPATCH_QUEUE_PRIORITY_HIGH, 0);
  dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 40 * NSEC_PER_MSEC), q, ^{
    [state finishWithMessage:@"late-reply"];
  });
  NSString *msg = [state waitWithTimeoutNanoseconds:10 * NSEC_PER_MSEC
                                     timeoutMessage:@"timeout"];
  if (![msg isEqual:@"timeout"]) return NO;
  // Wait past late-reply delivery to prove concurrent ARC write causes no crash or mutation.
  usleep(60000);
  if ([state finishWithMessage:@"duplicate"]) return NO;
  return YES;
}

static BOOL testCloseInterruptsBlockedCall(void) {
  YYTunnelCallState *state = [YYTunnelCallState new];
  os_unfair_lock_lock(&gClientLock);
  gPendingCall = state;
  os_unfair_lock_unlock(&gClientLock);
  dispatch_queue_t q = dispatch_get_global_queue(DISPATCH_QUEUE_PRIORITY_HIGH, 0);
  dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 20 * NSEC_PER_MSEC), q, ^{
    YYTunnelClose();
  });
  NSDate *started = [NSDate date];
  NSString *msg = [state waitWithTimeoutNanoseconds:5ULL * NSEC_PER_SEC
                                     timeoutMessage:@"timeout"];
  NSTimeInterval elapsed = -[started timeIntervalSinceNow];
  return [msg isEqual:@"TUN 服务已关闭"] && elapsed < 1.0;
}

int main(void) {
  @autoreleasepool {
    const char *raw = YYHostHash();
    if (!raw) return 2;
    NSString *real = [NSString stringWithUTF8String:raw];
    free((void *)raw);
    NSString *wrong = @"0000000000000000000000000000000000000000";
    if (!probe(real, real, NO)) return 3;
    if (!probe(real, real, YES)) return 7;
    if (probe(real, wrong, NO) || probe(wrong, real, NO)) return 4;
    if (!testCallStateTimeoutRace()) return 8;
    if (!testCloseInterruptsBlockedCall()) return 9;
    puts("peer accepted, start/pipe, timeout race & close wakeup verified, wrong server and client rejected");
  }
  return 0;
}
