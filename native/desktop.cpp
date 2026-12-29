// Run the fixed, local request reader through the interactive Explorer desktop.
// The caller is the WinForms STA. Only a random rendezvous ID goes on the command line.
#define WIN32_LEAN_AND_MEAN
#define _WIN32_WINNT 0x0A00
#include <windows.h>
#include <ole2.h>
#include <servprov.h>
#include <shlobj.h>
#include <shldisp.h>
#include <exdisp.h>
#include <shlguid.h>
#include <wrl/client.h>
#include <cwchar>
#pragma comment(lib, "ole32.lib")
#pragma comment(lib, "oleaut32.lib")
#pragma comment(lib, "uuid.lib")
using Microsoft::WRL::ComPtr;

#define PV_CHECK_HR(expr) do { HRESULT hr_=(expr); if(FAILED(hr_))return hr_; } while(0)

static HRESULT OpenReader(bool share,
    const wchar_t* engine, const wchar_t* folder, const wchar_t* id) {
    if (!id || !engine || !folder || wcslen(id)!=32 ||
        wcsspn(id,L"0123456789abcdef")!=32) return E_INVALIDARG;
    ComPtr<IShellWindows> windows;
    PV_CHECK_HR(CoCreateInstance(CLSID_ShellWindows,nullptr,CLSCTX_LOCAL_SERVER,
                              IID_PPV_ARGS(windows.GetAddressOf())));
    VARIANT location={},root={};
    location.vt=VT_I4;
    location.lVal=CSIDL_DESKTOP;
    long hwnd=0;
    ComPtr<IDispatch> desktop;
    PV_CHECK_HR(windows->FindWindowSW(&location,&root,SWC_DESKTOP,&hwnd,SWFO_NEEDDISPATCH,
                                    desktop.GetAddressOf()));
    if (!desktop) return HRESULT_FROM_WIN32(ERROR_NOT_FOUND);
    ComPtr<IServiceProvider> services;
    PV_CHECK_HR(desktop.As(&services));
    ComPtr<IShellBrowser> browser;
    PV_CHECK_HR(services->QueryService(SID_STopLevelBrowser,IID_PPV_ARGS(browser.GetAddressOf())));
    ComPtr<IShellView> view;
    PV_CHECK_HR(browser->QueryActiveShellView(view.GetAddressOf()));
    ComPtr<IDispatch> background,automation;
    PV_CHECK_HR(view->GetItemObject(SVGIO_BACKGROUND,IID_PPV_ARGS(background.GetAddressOf())));
    ComPtr<IShellFolderViewDual> directory;
    PV_CHECK_HR(background.As(&directory));
    PV_CHECK_HR(directory->get_Application(automation.GetAddressOf()));
    ComPtr<IShellDispatch2> shell;
    PV_CHECK_HR(automation.As(&shell));
    wchar_t arguments[64]={};
    if (swprintf_s(arguments,_countof(arguments),share?L"--share-client %ls":L"browser-pipe %ls",id)<0) return E_INVALIDARG;
    VARIANT params={},cwd={},verb={},show={};
    params.vt=cwd.vt=verb.vt=VT_BSTR;
    params.bstrVal=SysAllocString(arguments);
    cwd.bstrVal=SysAllocString(folder);
    verb.bstrVal=SysAllocString(L"open");
    show.vt=VT_I4;
    show.lVal=SW_SHOWNORMAL;
    BSTR file=SysAllocString(engine);
    HRESULT status=E_OUTOFMEMORY;
    if (file && params.bstrVal && cwd.bstrVal && verb.bstrVal)
        status=shell->ShellExecute(file,params,cwd,verb,show);
    SysFreeString(file);
    VariantClear(&params);
    VariantClear(&cwd);
    VariantClear(&verb);
    return status;
}

extern "C" __declspec(dllexport) HRESULT WINAPI OpenBrowserReader(
    const wchar_t* engine, const wchar_t* folder, const wchar_t* id){
    return OpenReader(false,engine,folder,id);
}
extern "C" __declspec(dllexport) HRESULT WINAPI OpenShareReader(
    const wchar_t* desktop, const wchar_t* folder, const wchar_t* id){
    return OpenReader(true,desktop,folder,id);
}
