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

static DWORD gTargetPid=0;

static std::atomic<long> gProp{0}, gStruct{0}, gFocus{0};
static IUIAutomation* gAuto=nullptr;

static void PrintRid(const int* rid, int n){
    printf("[");
    for(int i=0;i<n;i++) printf("%s%d", i?",":"", rid[i]);
    printf("]");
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
        constexpr int MaxRuntimeIdParts = 8;
        int rid[MaxRuntimeIdParts]{};
        int count = 0;
        HRESULT readResult = S_OK;
        bool truncated = false;
        if (pRuntimeId) {
            LONG lower = 0, upper = -1;
            readResult = SafeArrayGetLBound(pRuntimeId, 1, &lower);
            if (SUCCEEDED(readResult)) readResult = SafeArrayGetUBound(pRuntimeId, 1, &upper);
            if (SUCCEEDED(readResult)) {
                for (LONG index = lower; index <= upper; ++index) {
                    if (count == MaxRuntimeIdParts) {
                        truncated = true;
                        break;
                    }
                    readResult = SafeArrayGetElement(pRuntimeId, &index, &rid[count]);
                    if (FAILED(readResult)) break;
                    ++count;
                    if (index == upper) break;
                }
            }
        }
        printf("STRUCT#%ld pid=%d type=%d rt=", c, pid, (int)type);
        PrintRid(rid, count);
        if (!pRuntimeId) printf(" rt_status=null");
        else if (FAILED(readResult)) printf(" rt_status=error:0x%08lx", (unsigned long)readResult);
        else if (truncated) printf(" rt_status=truncated");
        printf("\n");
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
    if(argc<3 || argc>4 || (argc==4 && wcscmp(argv[3],L"--invoke")!=0)){
        fprintf(stderr,"Usage: uia_receiver.exe <fixture-class> <test-pid> [--invoke]\n");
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
    if(ready && fixture){
        wchar_t eventName[64]; swprintf_s(eventName,L"OpsToolDay22_Go_%lu",gTargetPid);
        HANDLE go=OpenEventW(EVENT_MODIFY_STATE,FALSE,eventName);
        ready=go && SetEvent(go);
        if(go) CloseHandle(go);
        printf(ready?"GO signaled\n":"FAIL GO handshake\n"); fflush(stdout);
    }
    bool invoked=false;
    if(ready && wantInvoke){
        IUIAutomationCondition* cond=nullptr; gAuto->CreateTrueCondition(&cond);
        IUIAutomationElementArray* arr=nullptr;
        if(cond && SUCCEEDED(root->FindAll(TreeScope_Descendants,cond,&arr)) && arr){
            int n=0; arr->get_Length(&n);
            // D1: 触发前枚举同一 PID/HWND 子节点完整 RuntimeID 快照，供与被移除回调对照。
            for(int i=0;i<n;i++){
                IUIAutomationElement* e=nullptr;
                if(!SUCCEEDED(arr->GetElement(i,&e)) || !e) continue;
                int pid=0;
                if(SUCCEEDED(e->get_CurrentProcessId(&pid)) && static_cast<DWORD>(pid)==gTargetPid){
                    BSTR nm=nullptr;
                    if(SUCCEEDED(e->get_CurrentName(&nm)) && nm){
                        SAFEARRAY* rid=nullptr; int rb[8]{}; int rc=0;
                        if(SUCCEEDED(e->GetRuntimeId(&rid)) && rid){
                            LONG lo=0,hi=-1; SafeArrayGetLBound(rid,1,&lo); SafeArrayGetUBound(rid,1,&hi);
                            for(LONG k=lo;k<=hi && rc<8;k++){ int v=0; SafeArrayGetElement(rid,&k,&v); rb[rc++]=v; }
                            SafeArrayDestroy(rid);
                        }
                        printf("PRE_ENUM pid=%d rt=", pid); PrintRid(rb,rc);
                        printf(" name=\""); wprintf(L"%ls", nm); printf("\"\n");
                        SysFreeString(nm);
                    }
                }
                e->Release();
            }
            fflush(stdout);
            // 触发：Invoke 目标 PID 的「执行查询」按钮。
            for(int i=0;i<n;i++){
                IUIAutomationElement* e=nullptr;
                if(!SUCCEEDED(arr->GetElement(i,&e)) || !e) continue;
                BSTR nm=nullptr;
                if(SUCCEEDED(e->get_CurrentName(&nm)) && nm){
                    int pid=0;
                    if(!invoked && SUCCEEDED(e->get_CurrentProcessId(&pid)) && static_cast<DWORD>(pid)==gTargetPid && wcscmp(nm,L"\u6267\u884c\u67e5\u8be2")==0){
                        IUIAutomationInvokePattern* ip=nullptr;
                        if(SUCCEEDED(e->GetCurrentPattern(UIA_InvokePatternId,(IUnknown**)&ip)) && ip){
                            HRESULT hr=ip->Invoke(); invoked=SUCCEEDED(hr);
                            printf("INVOKE hr=0x%08lx\n",(unsigned long)hr); ip->Release();
                        }
                    }
                    SysFreeString(nm);
                }
                e->Release();
            }
            arr->Release();
        }
        if(cond) cond->Release();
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
