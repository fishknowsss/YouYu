#import "product/tun/Client.m"

@interface Probe : NSObject <NSXPCListenerDelegate, YYTunnel>
@property(nonatomic,copy) NSString *requirement;
@end
@implementation Probe
-(BOOL)listener:(NSXPCListener *)listener shouldAcceptNewConnection:(NSXPCConnection *)conn {
  [conn setCodeSigningRequirement:self.requirement];
  conn.exportedInterface=[NSXPCInterface interfaceWithProtocol:@protocol(YYTunnel)];
  conn.exportedObject=self;
  [conn resume];
  return YES;
}
-(void)status:(void (^)(NSString *))reply { reply(@"accepted"); }
-(void)start:(int)p reply:(void (^)(NSString *))reply { reply(@""); }
-(void)stop:(void (^)(NSString *))reply { reply(@""); }
@end
static BOOL probe(NSString *host,NSString *service) {
  NSXPCListener *listener=[NSXPCListener anonymousListener];
  Probe *delegate=[Probe new];
  delegate.requirement=YYRequirement(YYHost,host);
  [listener setConnectionCodeSigningRequirement:delegate.requirement];
  listener.delegate=delegate;
  [listener resume];
  NSXPCConnection *conn = [[NSXPCConnection alloc] initWithListenerEndpoint:listener.endpoint];
  conn.remoteObjectInterface=[NSXPCInterface interfaceWithProtocol:@protocol(YYTunnel)];
  [conn setCodeSigningRequirement:YYRequirement(YYHost, service)];
  [conn resume];
  dispatch_semaphore_t done=dispatch_semaphore_create(0);
  __block BOOL accepted=NO;
  id<YYTunnel> remote=[conn remoteObjectProxyWithErrorHandler:^(NSError *e){ dispatch_semaphore_signal(done); }];
  [remote status:^(NSString *message){ accepted=[message isEqual:@"accepted"]; dispatch_semaphore_signal(done); }];
  if (dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW,3*NSEC_PER_SEC))) exit(5);
  [conn invalidate];
  [listener invalidate];
  return accepted;
}
int main(void) {
 @autoreleasepool {
  const char *raw=YYHostHash();
  if (!raw) return 2;
  NSString *real=[NSString stringWithUTF8String:raw];
  free((void *)raw);
  NSString *wrong=@"0000000000000000000000000000000000000000";
  if(!probe(real,real)) return 3;
  if(probe(real,wrong)||probe(wrong,real)) return 4;
  puts("peer accepted, wrong server and client rejected");
 }
 return 0;
}
