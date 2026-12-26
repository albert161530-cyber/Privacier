// Test-only stand-ins exercise control flow. They cannot validate Windows ABI or packet filtering.
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <assert.h>
#include <stdio.h>
#define WINAPI
#define __declspec(x)
typedef unsigned DWORD,UINT32;
typedef int BOOL;
typedef unsigned char BYTE;
typedef void *HANDLE;
typedef struct {DWORD x;unsigned short y,z;BYTE Data4[8];} GUID;
typedef struct {DWORD flags,txnWaitTimeoutInMSec;} FWPM_SESSION0;
typedef struct {wchar_t *name;} Display;
typedef struct {GUID subLayerKey;Display displayData;DWORD flags,weight;} FWPM_SUBLAYER0;
typedef struct {DWORD type;} FWP_BYTE_BLOB;
typedef struct {DWORD type; union{BYTE uint8;unsigned short uint16;DWORD uint32;uint64_t *uint64;FWP_BYTE_BLOB *byteBlob;};} val;
typedef struct {GUID fieldKey;DWORD matchType;val conditionValue;} FWPM_FILTER_CONDITION0;
typedef struct {GUID filterKey,subLayerKey,layerKey;Display displayData;DWORD flags,numFilterConditions;val weight,action;FWPM_FILTER_CONDITION0 *filterCondition;} FWPM_FILTER0;
typedef struct {uint64_t Value;} NET_LUID;
static GUID FWPM_LAYER_ALE_AUTH_CONNECT_V4={1},FWPM_LAYER_ALE_AUTH_CONNECT_V6={2},FWPM_LAYER_OUTBOUND_IPPACKET_V4={3},FWPM_LAYER_OUTBOUND_IPPACKET_V6={4},FWPM_CONDITION_IP_REMOTE_ADDRESS={5},FWPM_CONDITION_ALE_APP_ID={6},FWPM_CONDITION_IP_LOCAL_INTERFACE={7},FWPM_CONDITION_IP_PROTOCOL={8},FWPM_CONDITION_IP_REMOTE_PORT={9};
enum{FALSE,TRUE,FWPM_SESSION_FLAG_DYNAMIC,RPC_C_AUTHN_WINNT,FWP_UINT8,FWP_ACTION_PERMIT,FWP_ACTION_BLOCK,FWPM_FILTER_FLAG_PERSISTENT=8,FWPM_TXN_READ_ONLY,FWP_E_SUBLAYER_NOT_FOUND,FWPM_SUBLAYER_FLAG_PERSISTENT,FWP_E_FILTER_NOT_FOUND,FWPM_FILTER_FLAG_DISABLED=16,ERROR_INVALID_DATA,ERROR_INVALID_PARAMETER=87,FWP_MATCH_EQUAL,FWP_UINT32,FWP_BYTE_BLOB_TYPE,IPPROTO_TCP,IPPROTO_UDP=17,FWP_UINT64,FWP_UINT16,ERROR_SUCCESS=0};
#define IsEqualGUID(a,b) (!memcmp(a,b,sizeof(GUID)))
static FWPM_SUBLAYER0 sub0;
static FWP_BYTE_BLOB app0;
static int udpPermits,restricted,allApps;
static FWPM_FILTER0 items[4];
static int permits,fail;
static int FwpmEngineOpen0(void*a,int b,void*c,FWPM_SESSION0*s,HANDLE*h){*h=calloc(1,1);return 0;}
static int FwpmEngineClose0(HANDLE h){free(h);return 0;}
#define FwpmTransactionBegin0(a,b) 0
#define FwpmTransactionCommit0(a) 0
#define FwpmTransactionAbort0(a) ((void)0)
#define FwpmFreeMemory0(a) ((void)0)
#define ConvertInterfaceGuidToLuid(a,b) 0
static int FwpmGetAppIdFromFileName0(const wchar_t *name,FWP_BYTE_BLOB **p){*p=&app0;return 0;}
static int FwpmSubLayerGetByKey0(HANDLE h,const GUID*g,FWPM_SUBLAYER0 **p){*p=&sub0;return sub0.flags?0:FWP_E_SUBLAYER_NOT_FOUND;}
static int FwpmSubLayerAdd0(HANDLE h,FWPM_SUBLAYER0 *s,void*p){sub0=*s;return 0;}
static int FwpmSubLayerDeleteByKey0(HANDLE h,const GUID*g){sub0.flags=0;return 0;}
static int FwpmFilterGetByKey0(HANDLE h,GUID*g,FWPM_FILTER0 **p){*p=&items[g->Data4[7]-10];return (*p)->flags?0:FWP_E_FILTER_NOT_FOUND;}
static int FwpmFilterAdd0(HANDLE h,FWPM_FILTER0*f,void*a,void*b){
 if(f->flags){assert(f->action.type==FWP_ACTION_BLOCK);items[f->filterKey.Data4[7]-10]=*f;}
 else {if(fail)return 99;assert(f->numFilterConditions&&f->action.type==FWP_ACTION_PERMIT);permits++;
  if(f->numFilterConditions>=3){
   FWPM_FILTER_CONDITION0 *c=f->filterCondition;
   assert(IsEqualGUID(&f->layerKey,&FWPM_LAYER_ALE_AUTH_CONNECT_V4));
   assert(IsEqualGUID(&c[0].fieldKey,&FWPM_CONDITION_IP_REMOTE_ADDRESS)&&c[0].conditionValue.uint32==0x09090909);
   assert(IsEqualGUID(&c[1].fieldKey,&FWPM_CONDITION_IP_PROTOCOL)&&c[1].conditionValue.uint8==IPPROTO_UDP);
   assert(IsEqualGUID(&c[2].fieldKey,&FWPM_CONDITION_IP_REMOTE_PORT)&&c[2].conditionValue.type==FWP_UINT16);
   if(f->numFilterConditions==4){
    assert(c[2].conditionValue.uint16==443 && IsEqualGUID(&c[3].fieldKey,&FWPM_CONDITION_ALE_APP_ID));
    assert(c[3].matchType==FWP_MATCH_EQUAL&&c[3].conditionValue.byteBlob==&app0);
    restricted++;
   }else{assert(c[2].conditionValue.uint16==3478);allApps++;}
  }
  for(DWORD i=0;i<f->numFilterConditions;i++){
   if(IsEqualGUID(&f->filterCondition[i].fieldKey,&FWPM_CONDITION_IP_PROTOCOL) &&
      f->filterCondition[i].conditionValue.type==FWP_UINT8 &&
      f->filterCondition[i].conditionValue.uint8==IPPROTO_UDP)udpPermits++;
  }
 }
 return 0;
}
static int FwpmFilterDeleteByKey0(HANDLE h,GUID*g){items[g->Data4[7]-10].flags=0;return 0;}
