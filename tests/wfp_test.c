#define TSC_TEST_STUBS
#include "../native/wfp.c"
int main(){
 DWORD n;
 assert(!GuardPolicy(2,&n)&&n==0);
 assert(!GuardPolicy(1,&n)&&n==4);
 assert(!GuardPolicy(1,&n)&&n==4);
 assert(!GuardPermit(L"Tor",NULL,0,&group,NULL,0)&&permits==4);
 assert(exceptions!=NULL);
 HANDLE old=exceptions;
 assert(GuardPermit(L"Tor",NULL,1,&group,NULL,0)==ERROR_INVALID_PARAMETER&&exceptions==old);
 const wchar_t *onePT[]={L"Lyrebird"};
 fail=1;assert(GuardPermit(L"Tor",onePT,1,&group,NULL,0)==99&&exceptions==old);
 fail=0;
 assert(!GuardPermit(L"Tor",onePT,1,&group,NULL,0)&&permits==10&&udpPermits==1);
 const wchar_t *twoPT[]={L"Lyrebird",L"WebTunnel"};
 assert(!GuardPermit(L"Tor",twoPT,2,&group,NULL,0)&&permits==18&&udpPermits==3);
 DWORD peers[]={10,20};
 assert(!GuardPermit(L"Tor",NULL,0,&group,peers,2)&&permits==25&&udpPermits==3);
 assert(exceptions!=NULL);
 assert(!GuardPermit(L"Tor",onePT,1,&group,peers,2)&&udpPermits==4);
 const wchar_t *apps[]={L"media.exe",NULL};
 DWORD pairs[]={0x09090909,443,0x09090909,3478};
 assert(GuardPermitScoped(L"Tor",NULL,0,&group,NULL,0,apps,pairs,2)==ERROR_INVALID_PARAMETER);
 assert(!GuardPermitScoped(L"Tor",NULL,0,&group,peers,2,apps,pairs,2));
 assert(restricted==1 && allApps==1 && exceptions!=NULL);
 old=exceptions;
 for(unsigned i=0;i<4;i++){
  const DWORD bad[]={0,53,853,65536};
  pairs[1]=bad[i];
  assert(GuardPermitScoped(L"Tor",NULL,0,&group,peers,2,apps,pairs,1)==ERROR_INVALID_PARAMETER && exceptions==old);
 }
 pairs[1]=443;apps[0]=NULL;
 assert(GuardPermitScoped(L"Tor",NULL,0,&group,peers,2,apps,pairs,1)==ERROR_INVALID_PARAMETER && exceptions==old);
 assert(!GuardSeal()&&!exceptions);
 assert(!GuardSeal()&&!exceptions); // repeated seal must also be safe
 assert(!GuardPolicy(2,&n)&&n==4);
 items[1].flags=0;assert(!GuardPolicy(2,&n)&&n==3);
 assert(!GuardPolicy(1,&n)&&n==4);
 items[2].action.type=FWP_ACTION_PERMIT;assert(GuardPolicy(2,&n)==ERROR_INVALID_DATA);
 items[2].action.type=FWP_ACTION_BLOCK;
 assert(!GuardPolicy(0,&n)&&!n);
 assert(!GuardPolicy(2,&n)&&!n);
 puts("Guard transitions and scoped UDP checks passed against stubbed Windows APIs");
}
