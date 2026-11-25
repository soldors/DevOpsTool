// D1 (day-v22) native UIA external receiver (C++ MTA).
// Same non-window MTA thread performs COM subscribe AND remove. Native handlers
// (IUIAutomationPropertyChangedEventHandler / IUIAutomationStructureChangedEventHandler /
// IUIAutomationFocusChangedEventHandler) count and print: event source PID, property/event id,
// NEW value (from element current), RuntimeID (structure) and OLD value queried before trigger.
// Handshake: after subscribing, signal GO to the fixture; bounded wait; then print counts and exit.
// Usage: uia_receiver.exe <fixtureClass> <test-pid> [--invoke]
#include <windows.h>
#include <uiautomation.h>
#include <cstdlib>
#include <cerrno>
#include <cstdio>
#include <cwchar>
#include <atomic>
#include <string>

static DWORD gTargetPid=0;

static std::atomic<long> gProp{0}, gStruct{0}, gFocus{0};
static IUIAutomation* gAuto=nullptr;

static std::string FormatRuntimeId(SAFEARRAY* array) {
    if (!array) return "[] rt_status=null";
    if (SafeArrayGetDim(array) != 1) return "[] rt_status=invalid_dimensions";

    LONG lower = 0, upper = -1;
    HRESULT hr = SafeArrayGetLBound(array, 1, &lower);
    if (SUCCEEDED(hr)) hr = SafeArrayGetUBound(array, 1, &upper);
    std::string id = "[";
    constexpr int MaxRuntimeIdParts = 8;
    bool truncated = false;
    if (SUCCEEDED(hr)) {
        for (LONG index = lower, count = 0; index <= upper; ++index, ++count) {
            if (count == MaxRuntimeIdParts) {
                truncated = true;
                break;
            }
            LONG part = 0;
            hr = SafeArrayGetElement(array, &index, &part);
            if (FAILED(hr)) break;
            if (count) id += ',';
            id += std::to_string(part);
            if (index == upper) break;
        }
    }
    id += ']';
    if (FAILED(hr)) {
        char status[40]{};
        snprintf(status, sizeof(status), " rt_status=error:0x%08lx", static_cast<unsigned long>(hr));
        id += status;
    } else if (truncated) {
        id += " rt_status=truncated";
    }
    return id;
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
        auto tick = GetTickCount64();
        long c=++gStruct;
        int pid=0; if(sender){ int p=0; if(SUCCEEDED(sender->get_CurrentProcessId(&p))) pid=p; }
        printf("STRUCT#%ld pid=%d type=%d rt=%s tick_ms=%llu\n",
               c, pid, static_cast<int>(type), FormatRuntimeId(pRuntimeId).c_str(), tick);
        fflush(stdout);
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
        int pid=0;
        if(!sender || FAILED(sender->get_CurrentProcessId(&pid)) || static_cast<DWORD>(pid)!=gTargetPid) return S_OK;
        long c=++gFocus;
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
    const wchar_t* barrierName=nullptr;
    if(argc==5 && wcsncmp(argv[4],L"--barrier=",10)==0){ barrierName=argv[4]+10; argc=4; }
    if(argc<3 || argc>4 || (argc==4 && wcscmp(argv[3],L"--invoke")!=0)){
        fprintf(stderr,"Usage: uia_receiver.exe <fixture-class> <test-pid> [--invoke] [--barrier=<name>]\n");
        return 2;
    }
    if(!argv[2][0] || wcsspn(argv[2],L"0123456789")!=wcslen(argv[2])) return 2;
    errno=0;
    gTargetPid=wcstoul(argv[2],nullptr,10);
    if(gTargetPid==0 || errno==ERANGE) return 2;
    const wchar_t* cls=argv[1];
    const bool wantInvoke=argc==4;
    const bool fixture=wcscmp(cls,L"OpsToolDay22UiaFixture")==0;
    if(wantInvoke && wcscmp(cls,L"OpsToolWorkbench")!=0) return 2;
    HRESULT co=CoInitializeEx(nullptr, COINIT_MULTITHREADED);
    printf("receiver arch=%s MTA coinit=0x%08lx\n",
#ifdef _WIN64
        "x64",
#else
        "x86",
#endif
        (unsigned long)co);
    if(FAILED(co)) return 3;
    if(FAILED(CoCreateInstance(__uuidof(CUIAutomation),nullptr,CLSCTX_INPROC_SERVER,__uuidof(IUIAutomation),(void**)&gAuto))){
        printf("FAIL CoCreateInstance CUIAutomation\n"); return 3;
    }
    // find fixture window (wait up to 8s)
    HWND hw=nullptr; ULONGLONG t0=GetTickCount64();
    while(GetTickCount64()-t0<8000){
        hw=FindByClassPid(cls,gTargetPid);
        if(hw) break;
        Sleep(100);
    }
    if(!hw){ printf("FAIL fixture window not found\n"); return 4; }
    printf("fixture hwnd=%p pid=%lu\n",(void*)hw,gTargetPid);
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
    SAFEARRAY* psa=SafeArrayCreateVector(VT_I4,0,2);
    if(!psa) return 6;
    for(LONG i=0;i<2;i++) SafeArrayPutElement(psa,&i,&props[i]);
    HRESULT hp=gAuto->AddPropertyChangedEventHandler(root,(TreeScope)(TreeScope_Subtree),cache,ph,psa);
    SafeArrayDestroy(psa);
    HRESULT hs=gAuto->AddStructureChangedEventHandler(root,(TreeScope)(TreeScope_Subtree),cache,sh);
    HRESULT hf=gAuto->AddFocusChangedEventHandler(cache,fh);
    printf("SUBSCRIBED prop=0x%08lx struct=0x%08lx focus=0x%08lx\n",(unsigned long)hp,(unsigned long)hs,(unsigned long)hf); fflush(stdout);
    bool ready=SUCCEEDED(hp) && SUCCEEDED(hs) && SUCCEEDED(hf);
    bool invoked=false;
    if(ready && (wantInvoke || fixture)){
        IUIAutomationCondition* cond=nullptr; gAuto->CreateTrueCondition(&cond);
        IUIAutomationElementArray* arr=nullptr;
        if(cond && SUCCEEDED(root->FindAll(TreeScope_Descendants,cond,&arr)) && arr){
            int n=0; arr->get_Length(&n);
            for (int i = 0; i < n; ++i) {
                IUIAutomationElement* element = nullptr;
                if (FAILED(arr->GetElement(i, &element)) || !element) continue;
                int pid = 0;
                if (SUCCEEDED(element->get_CurrentProcessId(&pid)) && static_cast<DWORD>(pid) == gTargetPid) {
                    SAFEARRAY* id = nullptr;
                    HRESULT hr = element->GetRuntimeId(&id);
                    if (SUCCEEDED(hr)) {
                        printf("PRE_ENUM pid=%d rt=%s\n", pid, FormatRuntimeId(id).c_str());
                    } else {
                        printf("PRE_ENUM pid=%d rt_get_error=0x%08lx\n", pid, static_cast<unsigned long>(hr));
                    }
                    if (id) SafeArrayDestroy(id);
                }
                element->Release();
            }
            fflush(stdout);
            if(barrierName){
                printf("BARRIER_WAIT tick_ms=%llu\n",(unsigned long long)GetTickCount64()); fflush(stdout);
                HANDLE gate=OpenEventW(SYNCHRONIZE|EVENT_MODIFY_STATE,FALSE,barrierName);
                if(gate){
                    DWORD w=WaitForSingleObject(gate,15000);
                    printf("BARRIER_GO tick_ms=%llu wait=%lu\n",(unsigned long long)GetTickCount64(),(unsigned long)w); fflush(stdout);
                    CloseHandle(gate);
                } else {
                    printf("BARRIER_OPEN_FAIL err=%lu\n",(unsigned long)GetLastError()); fflush(stdout);
                }
            }
            for (int i = 0; wantInvoke && !invoked && i < n; ++i) {
                IUIAutomationElement* element = nullptr;
                if (FAILED(arr->GetElement(i, &element)) || !element) continue;
                int pid = 0;
                if (SUCCEEDED(element->get_CurrentProcessId(&pid)) && static_cast<DWORD>(pid) == gTargetPid) {
                    BSTR name = nullptr;
                    if (SUCCEEDED(element->get_CurrentName(&name)) && name &&
                        wcscmp(name, L"\u6267\u884c\u67e5\u8be2") == 0) {
                        IUIAutomationInvokePattern* pattern = nullptr;
                        if (SUCCEEDED(element->GetCurrentPattern(UIA_InvokePatternId, reinterpret_cast<IUnknown**>(&pattern))) && pattern) {
                            HRESULT hr = pattern->Invoke();
                            invoked = SUCCEEDED(hr);
                            printf("INVOKE hr=0x%08lx\n", static_cast<unsigned long>(hr));
                            pattern->Release();
                        }
                    }
                    SysFreeString(name);
                }
                element->Release();
            }
            arr->Release();
        }
        if(cond) cond->Release();
    }
    if(ready && fixture){
        wchar_t eventName[64]; swprintf_s(eventName,L"OpsToolDay22_Go_%lu",gTargetPid);
        HANDLE go=OpenEventW(EVENT_MODIFY_STATE,FALSE,eventName);
        ready=go && SetEvent(go);
        if(go) CloseHandle(go);
        printf(ready?"GO signaled\n":"FAIL GO handshake\n"); fflush(stdout);
    }
    ready=ready && (!wantInvoke || invoked);
    ULONGLONG t1=GetTickCount64();
    while(ready && GetTickCount64()-t1<5000){ MSG msg; while(PeekMessageW(&msg,nullptr,0,0,PM_REMOVE)){TranslateMessage(&msg);DispatchMessageW(&msg);} Sleep(30); }
    printf("COUNTS prop=%ld struct=%ld focus=%ld\n",(long)gProp,(long)gStruct,(long)gFocus); fflush(stdout);
    // remove on same thread (remove takes element for prop/structure, handler for focus)
    if(gAuto){ if(hp==S_OK) gAuto->RemovePropertyChangedEventHandler(root,ph); if(hs==S_OK) gAuto->RemoveStructureChangedEventHandler(root,sh); if(hf==S_OK) gAuto->RemoveFocusChangedEventHandler(fh); }
    if(ph) ph->Release(); if(sh) sh->Release(); if(fh) fh->Release();
    if(root) root->Release(); if(child) child->Release(); if(first&&first!=child) first->Release(); if(walker) walker->Release(); if(cache) cache->Release();
    int nonzero = (gProp.load()+gStruct.load())>0;
    printf("NONZERO_PROP_OR_STRUCT=%d\n",nonzero); fflush(stdout);
    gAuto->Release(); CoUninitialize();
    printf("EXIT\n"); fflush(stdout);
    return ready && nonzero?0:1;
}

