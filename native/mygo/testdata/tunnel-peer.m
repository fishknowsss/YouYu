#import "product/tun/Client.m"

@interface Probe : NSObject <NSXPCListenerDelegate, YYTunnel>
@property(nonatomic, copy) NSString *requirement;
@property(nonatomic) int lastMixedPort;
@property(nonatomic) int lastDnsPort;
@property(nonatomic) int lastChildPid;
@property(nonatomic) BOOL sawPipe;
@property(atomic) BOOL rejectProbe;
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
- (void)probe:(void (^)(NSString *))reply {
  reply(self.rejectProbe ? @"denied" : @"");
}
- (void)status:(void (^)(NSString *))reply {
  reply(@"");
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

static BOOL call(const char *op) {
  const char *message = YYTunnelCall(op, 20001, 20002, 12345, "", "");
  if (!message) return YES;
  free((void *)message);
  return NO;
}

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
  os_unfair_lock_lock(&gClientLock);
  gConnection = conn;
  os_unfair_lock_unlock(&gClientLock);
  BOOL ok = call("probe");
  if (ok && testStart) {
    ok = call("start") && delegate.lastMixedPort == 20001 &&
         delegate.lastDnsPort == 20002 && delegate.lastChildPid == 12345 && delegate.sawPipe;
    int fd = gLivenessWriteFd;
    delegate.rejectProbe = YES;
    ok = ok && fd >= 0 && !call("probe") && gLivenessWriteFd == fd;
    delegate.rejectProbe = NO;
    ok = ok && call("probe") && call("status") && call("stop") &&
         gLivenessWriteFd == -1 && call("probe");
  }
  YYTunnelClose();
  [listener invalidate];
  return ok;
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
    puts("peer accepted, probe/reuse, start/pipe, timeout race & close wakeup verified, wrong server and client rejected");
  }
  return 0;
}
