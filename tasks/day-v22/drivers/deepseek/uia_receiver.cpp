// D1 (day-v22) native UIA external receiver (C++ MTA).
// Same non-window MTA thread performs COM subscribe AND remove. Native handlers
// (IUIAutomationPropertyChangedEventHandler / IUIAutomationStructureChangedEventHandler /
// IUIAutomationFocusChangedEventHandler) count and print: event source PID, property/event id,
// NEW value (from element current), RuntimeID (structure) and OLD value queried before trigger.
// Handshake: after subscribing, signal GO to the fixture; bounded wait; then print counts and exit.
// Usage: uia_receiver.exe <fixtureClass> [--trigger-go]
#include <windows.h>
#include <uiautomation.h>
#include <eventtoken.h>
#include <cstdio>
#include <cwchar>
#include <atomic>

static const wchar_t* kGoEvt      = L"OpsToolDay22_Go";
static const wchar_t* kReadyEvt   = L"OpsToolDay22_Ready";

static std::atomic<long> gProp{0}, gStruct{0}, gFocus{0};
static IUIAutomation* gAuto=nullptr;

static void PrintRid(const int* rid, int n){
    printf("[");
    for(int i=0;i<n;i++) printf("%s%d", i?",":"", rid[i]);
    printf("]");
}
static int GetRid(IUIAutomationElement* e, int* out, int cap){
    SAFEARRAY* sa=nullptr; if(!e) return 0;
    if(FAILED(e->GetRuntimeId(&sa))||!sa) return 0;
    LONG lo=0,hi=-1; SafeArrayGetLBound(sa,0,&lo); SafeArrayGetUBound(sa,0,&hi);
    int n=0; for(LONG i=lo;i<=hi && n<cap;i++){ int v=0; SafeArrayGetElement(sa,&i,&v); out[n++]=v; }
    SafeArrayDestroy(sa); return n;
}
static IUIAutomationElement* SourceElement(IUIAutomation* au, IUIAutomationElement* src){
    return src; // the handler passes the source element directly
}

class PropHandler : public IUIAutomationPropertyChangedEventHandler {
public:
    std::atomic<ULONG> refs{1};
    HRESULT STDMETHODCALLTYPE QueryInterface(REFIID id, void** o) override {
        if(!o) return E_POINTER; *o=nullptr;
        if(id==__uuidof(IUnknown)||id==__uuidof(IUIAutomationPropertyChangedEventHandler)){ *o=this; AddRef(); return S_OK; }
        return E_NOINTERFACE;
    }
    ULONG STDMETHODCALLTYPE AddRef() override { return ++refs; }
    ULONG STDMETHODCALLTYPE Release() override { ULONG r=--refs; if(r==0) delete this; return r; }
    HRESULT STDMETHODCALLTYPE HandlePropertyChangedEvent(IUIAutomationElement* sender, PROPERTYID propId, VARIANT newValue) override {
        long c=++gProp;
        int pid=0; if(sender){ int p=0; if(SUCCEEDED(sender->get_CurrentProcessId(&p))) pid=p; }
        // new value: prefer the VARIANT passed by UIA; for Name also read current.
        if(propId==UIA_NamePropertyId){
            BSTR b=nullptr; if(sender && SUCCEEDED(sender->get_CurrentName(&b)) && b){ printf("PROP#%ld pid=%d Name new=\"%ls\"\n",c,pid,b); SysFreeString(b); }
            else printf("PROP#%ld pid=%d Name (variant vt=%d)\n",c,pid,newValue.vt);
        } else if(propId==UIA_IsEnabledPropertyId){
            BOOL en=FALSE; if(sender) sender->get_CurrentIsEnabled(&en);
            printf("PROP#%ld pid=%d IsEnabled new=%d (variant=%d)\n",c,pid,(int)en,(int)(newValue.vt==VT_BOOL?newValue.boolVal:0));
        } else {
            printf("PROP#%ld pid=%d propId=%d\n",c,pid,(int)propId);
        }
        fflush(stdout); return S_OK;
    }
};
class StructHandler : public IUIAutomationStructureChangedEventHandler {
public:
    std::atomic<ULONG> refs{1};
    HRESULT STDMETHODCALLTYPE QueryInterface(REFIID id, void** o) override {
        if(!o) return E_POINTER; *o=nullptr;
        if(id==__uuidof(IUnknown)||id==__uuidof(IUIAutomationStructureChangedEventHandler)){ *o=this; AddRef(); return S_OK; }
        return E_NOINTERFACE;
    }
    ULONG STDMETHODCALLTYPE AddRef() override { return ++refs; }
    ULONG STDMETHODCALLTYPE Release() override { ULONG r=--refs; if(r==0) delete this; return r; }
    HRESULT STDMETHODCALLTYPE HandleStructureChangedEvent(IUIAutomationElement* sender, StructureChangeType type, SAFEARRAY* pRuntimeId) override {
        long c=++gStruct;
        int pid=0; if(sender){ int p=0; if(SUCCEEDED(sender->get_CurrentProcessId(&p))) pid=p; }
        int rid[8]; int n=0;
        if(pRuntimeId){ LONG lo=0,hi=-1; SafeArrayGetLBound(pRuntimeId,0,&lo); SafeArrayGetUBound(pRuntimeId,0,&hi); for(LONG i=lo;i<=hi&&n<8;i++){int v=0;SafeArrayGetElement(pRuntimeId,&i,&v);rid[n++]=v;} }
        printf("STRUCT#%ld pid=%d type=%d rt=",c,pid,(int)type); PrintRid(rid,n); printf("\n"); fflush(stdout);
        return S_OK;
    }
};
class FocusHandler : public IUIAutomationFocusChangedEventHandler {
public:
    std::atomic<ULONG> refs{1};
    HRESULT STDMETHODCALLTYPE QueryInterface(REFIID id, void** o) override {
        if(!o) return E_POINTER; *o=nullptr;
        if(id==__uuidof(IUnknown)||id==__uuidof(IUIAutomationFocusChangedEventHandler)){ *o=this; AddRef(); return S_OK; }
        return E_NOINTERFACE;
    }
    ULONG STDMETHODCALLTYPE AddRef() override { return ++refs; }
    ULONG STDMETHODCALLTYPE Release() override { ULONG r=--refs; if(r==0) delete this; return r; }
    HRESULT STDMETHODCALLTYPE HandleFocusChangedEvent(IUIAutomationElement* sender) override {
        long c=++gFocus; int pid=0; if(sender){ int p=0; if(SUCCEEDED(sender->get_CurrentProcessId(&p))) pid=p; }
        printf("FOCUS#%ld pid=%d\n",c,pid); fflush(stdout); return S_OK;
    }
};

static HWND FindByClassPid(const wchar_t* cls, DWORD pid){
    struct Ctx{const wchar_t* cls; DWORD pid; HWND found;} ctx{cls,pid,nullptr};
    EnumWindows([](HWND h,LPARAM l)->BOOL{
        Ctx* c=(Ctx*)l; DWORD p=0; GetWindowThreadProcessId(h,&p); if(p!=c->pid) return TRUE;
        wchar_t cn[256]; GetClassNameW(h,cn,256); if(wcscmp(cn,c->cls)==0){ c->found=h; return FALSE; } return TRUE;
    },(LPARAM)&ctx);
    return ctx.found;
}

int wmain(int argc, wchar_t** argv){
    const wchar_t* cls = argc>1?argv[1]:L"OpsToolDay22UiaFixture";
    HRESULT co=CoInitializeEx(nullptr, COINIT_MULTITHREADED);
    printf("receiver arch=%s MTA coinit=0x%08lx\n",
#ifdef _WIN64
        "x64",
#else
        "x86",
#endif
        (unsigned long)co);
    if(FAILED(CoCreateInstance(__uuidof(CUIAutomation),nullptr,CLSCTX_INPROC_SERVER,__uuidof(IUIAutomation),(void**)&gAuto))){
        printf("FAIL CoCreateInstance CUIAutomation\n"); return 3;
    }
    // find fixture window (wait up to 8s)
    DWORD fpid=0; HWND hw=nullptr; ULONGLONG t0=GetTickCount64();
    while(GetTickCount64()-t0<8000){
        hw=FindWindowW(cls,nullptr);
        if(hw){ GetWindowThreadProcessId(hw,&fpid); break; }
        Sleep(100);
    }
    if(!hw){ printf("FAIL fixture window not found\n"); return 4; }
    printf("fixture hwnd=%p pid=%lu\n",(void*)hw,(unsigned long)fpid);
    IUIAutomationElement* root=nullptr;
    if(FAILED(gAuto->ElementFromHandle(hw,&root))||!root){ printf("FAIL ElementFromHandle\n"); return 5; }
    // QUERY OLD VALUES BEFORE TRIGGER (Name/IsEnabled of child; enumerate descendants)
    BSTR rootName=nullptr; if(SUCCEEDED(root->get_CurrentName(&rootName))&&rootName){ printf("old root name=\"%ls\"\n",rootName); SysFreeString(rootName);} 
    IUIAutomationTreeWalker* walker=nullptr; gAuto->get_ControlViewWalker(&walker);
    IUIAutomationElement* child=nullptr;
    // get first child via control view walker
    IUIAutomationElement* first=nullptr;
    if(walker && SUCCEEDED(walker->GetFirstChildElement(root,&first)) && first){
        child=first; BSTR n=nullptr; BOOL en=FALSE; if(SUCCEEDED(child->get_CurrentName(&n))&&n){ printf("old child name=\"%ls\"\n",n); SysFreeString(n);} child->get_CurrentIsEnabled(&en); printf("old child enabled=%d\n",(int)en);
    } else { printf("old child: none yet\n"); }
    // SUBSCRIBE on same MTA thread (COM interface: 4/4/2 arg forms, property filter via cache request)
    PropHandler* ph=new PropHandler(); StructHandler* sh=new StructHandler(); FocusHandler* fh=new FocusHandler();
    IUIAutomationCacheRequest* cache=nullptr; gAuto->CreateCacheRequest(&cache);
    if(cache){ cache->put_TreeScope((TreeScope)(TreeScope_Subtree)); cache->AddProperty(UIA_NamePropertyId); cache->AddProperty(UIA_IsEnabledPropertyId); }
    PROPERTYID props[]={UIA_NamePropertyId,UIA_IsEnabledPropertyId};
    SAFEARRAY* psa=SafeArrayCreateVector(VT_I4,0,2); for(LONG i=0;i<2;i++) SafeArrayPutElement(psa,&i,&props[i]);
    HRESULT hp=gAuto->AddPropertyChangedEventHandler(root,(TreeScope)(TreeScope_Subtree),cache,ph,psa);
    HRESULT hs=gAuto->AddStructureChangedEventHandler(root,(TreeScope)(TreeScope_Subtree),cache,sh);
    HRESULT hf=gAuto->AddFocusChangedEventHandler(cache,fh);
    printf("SUBSCRIBED prop=0x%08lx struct=0x%08lx focus=0x%08lx\n",(unsigned long)hp,(unsigned long)hs,(unsigned long)hf); fflush(stdout);
    // HANDSHAKE: signal GO to fixture, then bounded wait for callbacks.
    HANDLE go=OpenEventW(EVENT_MODIFY_STATE,FALSE,kGoEvt); if(!go) go=CreateEventW(nullptr,TRUE,FALSE,kGoEvt); if(go) SetEvent(go);
    printf("GO signaled\n"); fflush(stdout);
    // Optional trigger: if arg contains --invoke, invoke the 执行查询 button to change state.
    bool wantInvoke=false; for(int i=1;i<argc;i++){ if(wcscmp(argv[i],L"--invoke")==0) wantInvoke=true; }
    if(wantInvoke){
        IUIAutomationCondition* cond=nullptr; gAuto->CreateTrueCondition(&cond);
        IUIAutomationElementArray* arr=nullptr;
        if(cond && SUCCEEDED(root->FindAll(TreeScope_Descendants,cond,&arr)) && arr){
            int n=0; arr->get_Length(&n);
            for(int i=0;i<n;i++){ IUIAutomationElement* e=nullptr; if(SUCCEEDED(arr->GetElement(i,&e))&&e){ BSTR nm=nullptr; if(SUCCEEDED(e->get_CurrentName(&nm))&&nm){ if(wcscmp(nm,L"\u6267\u884c\u67e5\u8be2")==0){ IUIAutomationInvokePattern* ip=nullptr; if(SUCCEEDED(e->GetCurrentPattern(UIA_InvokePatternId,(IUnknown**)&ip))&&ip){ ip->Invoke(); printf("INVOKED run button\n"); ip->Release(); } } SysFreeString(nm);} e->Release(); } }
            arr->Release();
        }
        if(cond) cond->Release();
    }
    ULONGLONG t1=GetTickCount64();
    while(GetTickCount64()-t1<5000){ MSG msg; while(PeekMessageW(&msg,nullptr,0,0,PM_REMOVE)){TranslateMessage(&msg);DispatchMessageW(&msg);} Sleep(30); }
    printf("COUNTS prop=%ld struct=%ld focus=%ld\n",(long)gProp,(long)gStruct,(long)gFocus); fflush(stdout);
    // remove on same thread (remove takes element for prop/structure, handler for focus)
    if(gAuto){ if(hp==S_OK) gAuto->RemovePropertyChangedEventHandler(root,ph); if(hs==S_OK) gAuto->RemoveStructureChangedEventHandler(root,sh); if(hf==S_OK) gAuto->RemoveFocusChangedEventHandler(fh); }
    if(ph) ph->Release(); if(sh) sh->Release(); if(fh) fh->Release();
    if(root) root->Release(); if(child) child->Release(); if(first&&first!=child) first->Release(); if(walker) walker->Release(); if(cache) cache->Release();
    int nonzero = (gProp.load()+gStruct.load())>0;
    printf("NONZERO_PROP_OR_STRUCT=%d\n",nonzero); fflush(stdout);
    gAuto->Release(); CoUninitialize();
    printf("EXIT\n"); fflush(stdout);
    return nonzero?0:1;
}



