#import <Foundation/Foundation.h>
#import <Security/Security.h>

#define YYService @"studio.youyu.mac.tunnel"
#define YYHost @"studio.youyu.mac"
@protocol YYTunnel
- (void)approveSuccessor:(NSString *)hash reply:(void (^)(NSString *message))reply;
- (void)probe:(void (^)(NSString *message))reply;
- (void)start:(int)mixedPort
      dnsPort:(int)dnsPort
     childPid:(int)childPid
 livenessPipe:(NSFileHandle *)livenessPipe
        reply:(void (^)(NSString *message))reply;
- (void)status:(void (^)(NSString *message))reply;
- (void)stop:(void (^)(NSString *message))reply;
@end

// Ad-hoc signatures have no team. An identifier alone would trust any local
// program. Bind each end of the connection to this build's code directory.
static NSString *YYRequirement(NSString *identifier, NSString *hash) {
  if (hash.length != 40 ||
      [hash rangeOfCharacterFromSet:[[NSCharacterSet characterSetWithCharactersInString:
          @"0123456789abcdef"] invertedSet]].location != NSNotFound)
    return nil;
  return [NSString stringWithFormat:@"identifier \"%@\" and cdhash H\"%@\"", identifier, hash];
}
