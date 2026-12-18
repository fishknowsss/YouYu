#import "product/tun/Protocol.h"
static NSXPCConnection *connection;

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
const char *YYTunnelCall(const char *operation, int port, const char *label, const char *hash) {
  @autoreleasepool {
    NSString *op = [NSString stringWithUTF8String:operation];
    NSString *message = nil;
    if ([op isEqual:@"stop"] && !connection) {
      return NULL;
    } else {
      if (!connection) {
        NSString *requirement = YYRequirement(YYService, [NSString stringWithUTF8String:hash]);
        if (!requirement) return strdup("无法校验 TUN 服务");
        connection = [[NSXPCConnection alloc]
            initWithMachServiceName:[NSString stringWithUTF8String:label]
                            options:NSXPCConnectionPrivileged];
        connection.remoteObjectInterface =
            [NSXPCInterface interfaceWithProtocol:@protocol(YYTunnel)];
        [connection setCodeSigningRequirement:requirement];
        [connection resume];
      }
      dispatch_semaphore_t done = dispatch_semaphore_create(0);
      __block NSString *result = nil;
      id<YYTunnel> remote =
          [connection remoteObjectProxyWithErrorHandler:^(NSError *error) {
            result = @"无法连接已授权的 TUN 服务";
            dispatch_semaphore_signal(done);
          }];
      void (^reply)(NSString *) = ^(NSString *text) {
        result = text;
        dispatch_semaphore_signal(done);
      };
      if ([op isEqual:@"start"])
        [remote start:port reply:reply];
      else if ([op isEqual:@"status"])
        [remote status:reply];
      else
        [remote stop:reply];
      if (dispatch_semaphore_wait(
              done, dispatch_time(DISPATCH_TIME_NOW, 20 * NSEC_PER_SEC)) != 0)
        result = @"TUN 服务响应超时";
      message = result;
      if (message.length) {
        [connection invalidate];
        connection = nil;
      }
    }
    return message.length ? strdup(message.UTF8String) : NULL;
  }
}
