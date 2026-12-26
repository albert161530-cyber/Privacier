// Windows x64 SDK adapter. The Go engine owns mode selection and session lifetime.
#ifdef TSC_TEST_STUBS
#include "../tests/wfp_stub.h"
#else
#define _WIN32_WINNT 0x0A00
#define WIN32_LEAN_AND_MEAN
#include <winsock2.h>
#include <string.h>
#include <windows.h>
#include <ws2tcpip.h>
#include <rpc.h>
#include <initguid.h>
#include <fwpmu.h>
#include <iphlpapi.h>
#pragma comment(lib,"fwpuclnt.lib")
#pragma comment(lib,"iphlpapi.lib")
#endif
#define API __declspec(dllexport) DWORD WINAPI
#define TRY(call) do { rc=(call); if(rc!=ERROR_SUCCESS) goto done; } while(0)

static const GUID group={0xb5665aca,0xe4b2,0x47a1,{0xbb,0x03,0x83,0x5d,0x21,0x69,0x52,0x01}};
static const GUID *layers[]={&FWPM_LAYER_ALE_AUTH_CONNECT_V4,&FWPM_LAYER_ALE_AUTH_CONNECT_V6,
 &FWPM_LAYER_OUTBOUND_IPPACKET_V4,&FWPM_LAYER_OUTBOUND_IPPACKET_V6};
static HANDLE exceptions;
static GUID key(int i){GUID g=group;g.Data4[7]=(BYTE)(10+i);return g;}
static DWORD openEngine(HANDLE *h,BOOL dynamic){
 FWPM_SESSION0 s={0};
 s.flags=dynamic?FWPM_SESSION_FLAG_DYNAMIC:0;
 s.txnWaitTimeoutInMSec=5000;
 return FwpmEngineOpen0(NULL,RPC_C_AUTHN_WINNT,NULL,&s,h);
}
static DWORD filter(HANDLE h,int i,BOOL allow,FWPM_FILTER_CONDITION0 *conditions,UINT32 n){
 FWPM_FILTER0 f={0};
 f.displayData.name=allow?L"TSC temporary permission":L"TSC persistent outbound block";
 f.subLayerKey=group;f.layerKey=*layers[i];
 f.weight.type=FWP_UINT8;f.weight.uint8=allow?14:1;
 f.action.type=allow?FWP_ACTION_PERMIT:FWP_ACTION_BLOCK;
 f.numFilterConditions=n;f.filterCondition=conditions;
 if(!allow){f.filterKey=key(i);f.flags=FWPM_FILTER_FLAG_PERSISTENT;}
 return FwpmFilterAdd0(h,&f,NULL,NULL);
}
// 0 = remove, 1 = ensure, 2 = inspect. All four blocks change atomically.
API GuardPolicy(DWORD op,DWORD *count){
 HANDLE h=NULL;
 DWORD rc=0;
 FWPM_SUBLAYER0 *existing=NULL;
 FWPM_SUBLAYER0 sub={0};
 BOOL tx=FALSE;
 *count=0;
 TRY(openEngine(&h,FALSE));
 TRY(FwpmTransactionBegin0(h,op==2?FWPM_TXN_READ_ONLY:0));tx=TRUE;
 rc=FwpmSubLayerGetByKey0(h,&group,&existing);
 if(rc==FWP_E_SUBLAYER_NOT_FOUND){
  rc=0;
  if(op!=1)goto done;
  sub.subLayerKey=group;sub.displayData.name=L"Privacier network protection";
  sub.flags=FWPM_SUBLAYER_FLAG_PERSISTENT;sub.weight=0xa100;
  TRY(FwpmSubLayerAdd0(h,&sub,NULL));
 }else if(rc)goto done;
 for(int i=0;i<4;i++){
  GUID k=key(i);
  FWPM_FILTER0 *f=NULL;
  rc=FwpmFilterGetByKey0(h,&k,&f);
  if(rc==FWP_E_FILTER_NOT_FOUND){
   rc=0;
   if(op==1){TRY(filter(h,i,FALSE,NULL,0));(*count)++;}
   continue;
  }
  if(rc)goto done;
  BOOL valid=IsEqualGUID(&f->subLayerKey,&group)&&IsEqualGUID(&f->layerKey,layers[i])&&
   f->action.type==FWP_ACTION_BLOCK&&!f->numFilterConditions&&(f->flags&FWPM_FILTER_FLAG_PERSISTENT)&&(op==0||!(f->flags&FWPM_FILTER_FLAG_DISABLED));
  FwpmFreeMemory0((void**)&f);
  if(!valid){rc=ERROR_INVALID_DATA;goto done;}
  if(op==0){TRY(FwpmFilterDeleteByKey0(h,&k));}else (*count)++;
 }
 if(op==0){TRY(FwpmSubLayerDeleteByKey0(h,&group));}
 TRY(FwpmTransactionCommit0(h));tx=FALSE;
done:
 if(existing)FwpmFreeMemory0((void**)&existing);
 if(tx)FwpmTransactionAbort0(h);
 if(h)FwpmEngineClose0(h);
 return rc;
}
API GuardSeal(void){
 if(!exceptions)return 0;
 DWORD rc=FwpmEngineClose0(exceptions);
 if(!rc)exceptions=NULL;
 return rc;
}
static FWPM_FILTER_CONDITION0 remote(UINT32 ip){
 FWPM_FILTER_CONDITION0 c={0};
 c.fieldKey=FWPM_CONDITION_IP_REMOTE_ADDRESS;c.matchType=FWP_MATCH_EQUAL;
 c.conditionValue.type=FWP_UINT32;c.conditionValue.uint32=ip;return c;
}
// All UDP exceptions share the lifetime of the guarded session. The ALE
// decision narrows each tuple to the selected executable when one is given.
// A soft permit leaves blocks in other WFP sublayers in effect.
static DWORD scopedUDP(HANDLE h, const wchar_t *program, UINT32 ip, UINT32 port){
 DWORD rc=0;
 FWP_BYTE_BLOB *app=NULL;
 FWPM_FILTER_CONDITION0 c[4]={0};
 if(!ip || !port || port>65535 || port==53 || port==853 || (port==443 && !program))
  return ERROR_INVALID_PARAMETER;
 c[0]=remote(ip);
 c[1].fieldKey=FWPM_CONDITION_IP_PROTOCOL;c[1].matchType=FWP_MATCH_EQUAL;
 c[1].conditionValue.type=FWP_UINT8;c[1].conditionValue.uint8=IPPROTO_UDP;
 c[2].fieldKey=FWPM_CONDITION_IP_REMOTE_PORT;c[2].matchType=FWP_MATCH_EQUAL;
 c[2].conditionValue.type=FWP_UINT16;c[2].conditionValue.uint16=(unsigned short)port;
 if(program){
  TRY(FwpmGetAppIdFromFileName0(program,&app));
  c[3].fieldKey=FWPM_CONDITION_ALE_APP_ID;c[3].matchType=FWP_MATCH_EQUAL;
  c[3].conditionValue.type=FWP_BYTE_BLOB_TYPE;c[3].conditionValue.byteBlob=app;
 }
 TRY(filter(h,0,TRUE,c,program?4:3));
 TRY(filter(h,2,TRUE,c,1));
done:
 if(app)FwpmFreeMemory0((void**)&app);
 return rc;
}
// Commit a replacement before retiring the previous permission set. During bootstrap the packet
// layer permits the selected uplink, while ALE restricts new connections to Tor.
API GuardPermitScoped(const wchar_t *exe,const wchar_t **transportExes,UINT32 transportCount,const GUID *link,const UINT32 *ips,UINT32 n,
 const wchar_t **programs,const UINT32 *pairs,UINT32 count){
 if(count>48 || (count && (!n || !programs || !pairs)))return ERROR_INVALID_PARAMETER;
 HANDLE h=NULL;
 DWORD rc=0;
 BOOL tx=FALSE;
 NET_LUID luid={0};
 FWP_BYTE_BLOB *app=NULL,*transportApps[8]={0};
 FWPM_FILTER_CONDITION0 c[2]={0};
 if(transportCount>8 || (transportCount && !transportExes))return ERROR_INVALID_PARAMETER;
 TRY(ConvertInterfaceGuidToLuid(link,&luid));
 TRY(FwpmGetAppIdFromFileName0(exe,&app));
 for(UINT32 i=0;i<transportCount;i++)TRY(FwpmGetAppIdFromFileName0(transportExes[i],&transportApps[i]));
 TRY(openEngine(&h,TRUE));
 TRY(FwpmTransactionBegin0(h,0));tx=TRUE;
 c[0]=remote(0x7f000001);
 TRY(filter(h,0,TRUE,c,1));TRY(filter(h,2,TRUE,c,1));
 c[0].fieldKey=FWPM_CONDITION_ALE_APP_ID;
 c[0].conditionValue.type=FWP_BYTE_BLOB_TYPE;c[0].conditionValue.byteBlob=app;
 c[1].fieldKey=FWPM_CONDITION_IP_PROTOCOL;c[1].matchType=FWP_MATCH_EQUAL;
 c[1].conditionValue.type=FWP_UINT8;c[1].conditionValue.uint8=IPPROTO_TCP;
 TRY(filter(h,0,TRUE,c,2));
 for(UINT32 i=0;i<transportCount;i++){
  c[0].conditionValue.byteBlob=transportApps[i];
  c[1].conditionValue.uint8=IPPROTO_TCP;
  TRY(filter(h,0,TRUE,c,2));
  // Snowflake needs UDP. The persistent packet-layer policy still constrains
  // which UDP destinations/ports can pass until process-aware peer routing is enabled.
  if(!count){
   c[1].conditionValue.uint8=IPPROTO_UDP;
   TRY(filter(h,0,TRUE,c,2));
  }
 }
 c[0].conditionValue.byteBlob=app;
 c[0].fieldKey=FWPM_CONDITION_IP_LOCAL_INTERFACE;
 c[0].conditionValue.type=FWP_UINT64;c[0].conditionValue.uint64=&luid.Value;
 TRY(filter(h,2,TRUE,c,1));
 // The last transport rule used UDP. Permit the tunnel's TCP flows.
 if(n){c[1].conditionValue.uint8=IPPROTO_TCP;TRY(filter(h,0,TRUE,c,2));}
 for(UINT32 i=0;i<n;i++){c[0]=remote(ips[i]);TRY(filter(h,2,TRUE,c,1));}
 for(UINT32 i=0;i<count;i++)TRY(scopedUDP(h,programs[i],pairs[i*2],pairs[i*2+1]));
 TRY(FwpmTransactionCommit0(h));tx=FALSE;
 // Dynamic filters disappear as soon as the session is closed. Keep this
 // handle until a replacement has committed or the guard is sealed.
 rc=GuardSeal();
 if(rc==ERROR_SUCCESS){exceptions=h;h=NULL;}
 done:
 if(app)FwpmFreeMemory0((void**)&app);
 for(UINT32 i=0;i<transportCount;i++)if(transportApps[i])FwpmFreeMemory0((void**)&transportApps[i]);
 if(tx)FwpmTransactionAbort0(h);
 if(h)FwpmEngineClose0(h);
 return rc;
}

API GuardPermit(const wchar_t *exe,const wchar_t **transportExes,UINT32 transportCount,const GUID *link,const UINT32 *ips,UINT32 n){
 return GuardPermitScoped(exe,transportExes,transportCount,link,ips,n,NULL,NULL,0);
}

#if !defined(TSC_TEST_STUBS) && !defined(TSC_RECOVERY)
// Optional suggestions from the existing Windows filtering event buffer.
// Never turn on auditing, change collection settings or read packet payloads.
API RecentUDP(const wchar_t *program, UINT32 *pairs, UINT32 capacity, UINT32 *written){
 HANDLE h=NULL,iterator=NULL;
 DWORD rc=0;
 FWP_BYTE_BLOB *app=NULL;
 FWPM_NET_EVENT1 **events=NULL;
 FWPM_NET_EVENT_ENUM_TEMPLATE0 query={0};
 ULARGE_INTEGER now={0};
 const UINT32 required=FWPM_NET_EVENT_FLAG_IP_VERSION_SET|FWPM_NET_EVENT_FLAG_IP_PROTOCOL_SET|
   FWPM_NET_EVENT_FLAG_REMOTE_ADDR_SET|FWPM_NET_EVENT_FLAG_REMOTE_PORT_SET|FWPM_NET_EVENT_FLAG_APP_ID_SET;
 if(!program || !pairs || !written || capacity<1 || capacity>128)return ERROR_INVALID_PARAMETER;
 *written=0;
 TRY(FwpmGetAppIdFromFileName0(program,&app));
 TRY(openEngine(&h,FALSE));
 GetSystemTimeAsFileTime(&query.endTime);
 now.LowPart=query.endTime.dwLowDateTime;
 now.HighPart=query.endTime.dwHighDateTime;
 now.QuadPart-=15ULL*60*10000000;
 query.startTime.dwLowDateTime=now.LowPart;
 query.startTime.dwHighDateTime=now.HighPart;
 TRY(FwpmNetEventCreateEnumHandle0(h,&query,&iterator));
 for(UINT32 batch=0;batch<32 && *written<capacity;batch++){
  UINT32 count=0;
  TRY(FwpmNetEventEnum1(h,iterator,128,&events,&count));
  for(UINT32 i=0;i<count && *written<capacity;i++){
   FWPM_NET_EVENT1 *e=events[i];
   if(e->type!=FWPM_NET_EVENT_TYPE_CLASSIFY_DROP || !e->classifyDrop ||
      e->classifyDrop->msFwpDirection!=0x3901 || e->classifyDrop->isLoopback)continue;
   const FWPM_NET_EVENT_HEADER1 *header=&e->header;
   if((header->flags&required)!=required || header->ipVersion!=FWP_IP_VERSION_V4 ||
      header->ipProtocol!=IPPROTO_UDP || !header->appId.data || header->appId.size!=app->size ||
      memcmp(header->appId.data,app->data,app->size))continue;
   UINT32 ip=header->remoteAddrV4,port=header->remotePort;
   if(!ip || !port || port==53 || port==853)continue;
   UINT32 j=0;
   while(j<*written && (pairs[2*j]!=ip || pairs[2*j+1]!=port))j++;
   if(j==*written){pairs[2*j]=ip;pairs[2*j+1]=port;(*written)++;}
  }
  if(events){FwpmFreeMemory0((void**)&events);events=NULL;}
  if(count<128)break;
 }
done:
 if(events)FwpmFreeMemory0((void**)&events);
 if(iterator)FwpmNetEventDestroyEnumHandle0(h,iterator);
 if(h)FwpmEngineClose0(h);
 if(app)FwpmFreeMemory0((void**)&app);
 return rc;
}
#endif

#ifdef TSC_RECOVERY
// Standalone last resort. Never reset firewall profiles or unrelated filters.
int WINAPI wWinMain(HINSTANCE instance,HINSTANCE previous,PWSTR args,int show){
 (void)instance;(void)previous;(void)args;(void)show;
 const wchar_t *title=L"Privacier offline recovery";
 HANDLE mutex=CreateMutexW(NULL,FALSE,L"Global\\TorSystemController.SingleInstance");
 if(!mutex||GetLastError()==ERROR_ALREADY_EXISTS){
  MessageBoxW(NULL,L"Close Privacier first.",title,MB_ICONERROR);
  return 1;
 }
 if(MessageBoxW(NULL,L"Remove TSC's persistent WFP block? Direct Internet access may resume. "
  L"This will not restore routes or DNS. Run the dashboard in repair mode afterwards.",
  title,MB_YESNO|MB_DEFBUTTON2|MB_ICONWARNING)!=IDYES)return 0;
 DWORD count=0;
 DWORD rc=GuardPolicy(0,&count);
 MessageBoxW(NULL,rc?L"Removal failed. Keep the original application and recovery files.":L"Privacier block released. Run Privacier.exe --repair.",title,rc?MB_ICONERROR:MB_ICONINFORMATION);
 CloseHandle(mutex);return rc?1:0;
}
#endif
