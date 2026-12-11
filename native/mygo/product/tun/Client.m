// go:build darwin

#import "product/tun/Protocol.h"
#import <ServiceManagement/ServiceManagement.h>
static NSXPCConnection *connection;

int YYTunnelRegistration(void) {
  @autoreleasepool {
    return (int)[SMAppService
               daemonServiceWithPlistName:@"studio.youyu.mac.tunnel.plist"]
        .status;
  }
}
const char *YYTunnelCall(const char *operation, int port) {
  @autoreleasepool {
    NSString *op = [NSString stringWithUTF8String:operation];
    SMAppService *service = [SMAppService
        daemonServiceWithPlistName:@"studio.youyu.mac.tunnel.plist"];
    NSString *message = nil;
    if ([op isEqual:@"authorize"]) {
      if (!YYRequirement(YYService))
        message = @"TUN 需要使用 Apple 签名的应用";
      else if (service.status != SMAppServiceStatusEnabled) {
        NSError *error = nil;
        if (service.status != SMAppServiceStatusRequiresApproval)
          [service registerAndReturnError:&error];
        if (service.status == SMAppServiceStatusRequiresApproval) {
          [SMAppService openSystemSettingsLoginItems];
          message = @"请在登录项中允许 YouYu 后重新保存";
        } else if (service.status != SMAppServiceStatusEnabled) {
          message = @"请将 YouYu 放入应用程序文件夹，并允许后台服务";
        }
      }
    } else if ([op isEqual:@"unregister-check"]) {
      NSError *error = nil;
      if (service.status != SMAppServiceStatusNotRegistered &&
          ![service unregisterAndReturnError:&error])
        message = @"临时 TUN 服务尚未注销";
    } else if ([op isEqual:@"stop"] && !connection) {
      return NULL;
    } else {
      if (!connection) {
        NSString *requirement = YYRequirement(YYService);
        if (!requirement || service.status != SMAppServiceStatusEnabled)
          return strdup("请先在设置中授权 TUN");
        connection = [[NSXPCConnection alloc]
            initWithMachServiceName:YYService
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
