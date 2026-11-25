// D2 (day-v22) fixed UIA virtual-subtree reference fixture.
// Fixes day-v21 issues: (a) actually MUTATE the queried Name/IsEnabled/child-set BEFORE raising;
// (b) ChildAdded announced FROM the child provider, ChildRemoved FROM root carrying the removed id;
// (c) waits for a process-bound GO event before triggering changes.
// Output (stdout, UTF-8): ready, then per step the pre/post tree enumeration and raise HRESULT.
#include <windows.h>
#include <uiautomation.h>
#include <uiautomationcoreapi.h>
#include <cstdio>
#include <cwchar>

static const wchar_t* kClass = L"OpsToolDay22UiaFixture";

class Prov final : public IRawElementProviderSimple,
                   public IRawElementProviderFragment,
                   public IRawElementProviderFragmentRoot {
public:
    explicit Prov(bool isRoot):root(isRoot){}
    HWND window{}; Prov* peer{}; int enabled=1; wchar_t name[32]{}; bool childPresent=true; int childRid=42;
    HRESULT STDMETHODCALLTYPE QueryInterface(REFIID id, void** out) override {
        *out=nullptr;
        if(id==__uuidof(IUnknown)||id==__uuidof(IRawElementProviderSimple)) *out=static_cast<IRawElementProviderSimple*>(this);
        else if(id==__uuidof(IRawElementProviderFragment)) *out=static_cast<IRawElementProviderFragment*>(this);
        else if(root&&id==__uuidof(IRawElementProviderFragmentRoot)) *out=static_cast<IRawElementProviderFragmentRoot*>(this);
        if(!*out) return E_NOINTERFACE; AddRef(); return S_OK;
    }
    ULONG STDMETHODCALLTYPE AddRef() override { return InterlockedIncrement(&refs); }
    ULONG STDMETHODCALLTYPE Release() override { return InterlockedDecrement(&refs); }
    HRESULT STDMETHODCALLTYPE get_ProviderOptions(ProviderOptions* o) override { *o=ProviderOptions_ServerSideProvider; return S_OK; }
    HRESULT STDMETHODCALLTYPE GetPatternProvider(PATTERNID, IUnknown** o) override { *o=nullptr; return S_OK; }
    HRESULT STDMETHODCALLTYPE GetPropertyValue(PROPERTYID id, VARIANT* o) override {
        VariantInit(o);
        if(id==UIA_NamePropertyId){ o->vt=VT_BSTR; o->bstrVal=SysAllocString(root?L"fixture root":name); }
        else if(id==UIA_ControlTypePropertyId){ o->vt=VT_I4; o->lVal=root?UIA_WindowControlTypeId:UIA_ButtonControlTypeId; }
        else if(id==UIA_IsEnabledPropertyId){ o->vt=VT_BOOL; o->boolVal=enabled?VARIANT_TRUE:VARIANT_FALSE; }
        else if(id==UIA_IsContentElementPropertyId||id==UIA_IsControlElementPropertyId){ o->vt=VT_BOOL; o->boolVal=VARIANT_TRUE; }
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE get_HostRawElementProvider(IRawElementProviderSimple** o) override { *o=nullptr; return root?UiaHostProviderFromHwnd(window,o):S_OK; }
    HRESULT STDMETHODCALLTYPE Navigate(NavigateDirection d, IRawElementProviderFragment** o) override {
        *o=nullptr;
        if(root&&(d==NavigateDirection_FirstChild||d==NavigateDirection_LastChild)){ if(childPresent){ peer->AddRef(); *o=static_cast<IRawElementProviderFragment*>(peer);} }
        else if(!root&&d==NavigateDirection_Parent){ peer->AddRef(); *o=static_cast<IRawElementProviderFragment*>(peer); }
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE GetRuntimeId(SAFEARRAY** o) override {
        *o=nullptr; if(root) return S_OK;
        SAFEARRAY* a=SafeArrayCreateVector(VT_I4,0,2); if(!a) return E_OUTOFMEMORY;
        LONG v[]={UiaAppendRuntimeId,childRid};
        for(LONG i=0;i<2;i++){ HRESULT hr=SafeArrayPutElement(a,&i,&v[i]); if(FAILED(hr)){SafeArrayDestroy(a);return hr;} }
        *o=a; return S_OK;
    }
    HRESULT STDMETHODCALLTYPE get_BoundingRectangle(UiaRect* o) override { RECT r{}; GetWindowRect(window,&r);
        *o=root?UiaRect{(double)r.left,(double)r.top,(double)(r.right-r.left),(double)(r.bottom-r.top)}:UiaRect{(double)(r.left+20),(double)(r.top+50),100.0,26.0}; return S_OK; }
    HRESULT STDMETHODCALLTYPE GetEmbeddedFragmentRoots(SAFEARRAY** o) override { *o=nullptr; return S_OK; }
    HRESULT STDMETHODCALLTYPE SetFocus() override { ::SetFocus(window); return S_OK; }
    HRESULT STDMETHODCALLTYPE get_FragmentRoot(IRawElementProviderFragmentRoot** o) override { Prov* owner=root?this:peer; owner->AddRef(); *o=static_cast<IRawElementProviderFragmentRoot*>(owner); return S_OK; }
    HRESULT STDMETHODCALLTYPE ElementProviderFromPoint(double,double,IRawElementProviderFragment** o) override { (*o=nullptr); return S_OK; }
    HRESULT STDMETHODCALLTYPE GetFocus(IRawElementProviderFragment** o) override { *o=nullptr; return S_OK; }
private: const bool root; LONG refs{1};
};
static Prov gRoot(true), gChild(false);

static void EnumTree(const char* when){
    // enumerate what an external client would query (root children count, child name/enabled).
    printf("tree[%s] root_children=%d child_present=%d child_name=%ls child_enabled=%d\n",
        when, gRoot.childPresent?1:0, gRoot.childPresent?1:0, gChild.name, gChild.enabled);
    fflush(stdout);
}
static void RaiseName(){
    VARIANT o,n; VariantInit(&o);VariantInit(&n);
    o.vt=VT_BSTR;o.bstrVal=SysAllocString(L"nav-0"); n.vt=VT_BSTR;n.bstrVal=SysAllocString(gChild.name);
    HRESULT hr=UiaRaiseAutomationPropertyChangedEvent(static_cast<IRawElementProviderSimple*>(&gChild),UIA_NamePropertyId,o,n);
    printf("raise Name hr=0x%08lx old=\"nav-0\" new=\"%ls\"\n",(unsigned long)hr,gChild.name); fflush(stdout);
    VariantClear(&o);VariantClear(&n);
}
static void RaiseEnabled(){
    VARIANT o,n; VariantInit(&o);VariantInit(&n);
    o.vt=VT_BOOL;o.boolVal=VARIANT_TRUE; n.vt=VT_BOOL;n.boolVal=VARIANT_FALSE;
    HRESULT hr=UiaRaiseAutomationPropertyChangedEvent(static_cast<IRawElementProviderSimple*>(&gChild),UIA_IsEnabledPropertyId,o,n);
    printf("raise IsEnabled hr=0x%08lx old=TRUE new=FALSE\n",(unsigned long)hr); fflush(stdout);
}
static void RaiseChildAdded(){
    // SDK: ChildAdded is announced FROM the added (child) provider; runtime id param null/0.
    HRESULT hr=UiaRaiseStructureChangedEvent(static_cast<IRawElementProviderSimple*>(&gChild),StructureChangeType_ChildAdded,nullptr,0);
    printf("raise ChildAdded(from child) hr=0x%08lx rt=null len=0\n",(unsigned long)hr); fflush(stdout);
}
static void RaiseChildRemoved(int removedRid){
    int rid[2]={UiaAppendRuntimeId,removedRid};
    HRESULT hr=UiaRaiseStructureChangedEvent(static_cast<IRawElementProviderSimple*>(&gRoot),StructureChangeType_ChildRemoved,rid,2);
    printf("raise ChildRemoved(from root) hr=0x%08lx rt=[%d,%d]\n",(unsigned long)hr,rid[0],rid[1]); fflush(stdout);
}

static void RunSteps(){
    // t1: change Name then raise.
    wcscpy_s(gChild.name,L"nav-1"); EnumTree("after_name_change"); RaiseName();
    // t2: change enabled then raise.
    gChild.enabled=0; EnumTree("after_enabled_change"); RaiseEnabled();
    // t3: remove child then raise ChildRemoved from root carrying id.
    gRoot.childPresent=false; EnumTree("after_child_remove"); RaiseChildRemoved(gChild.childRid);
    // t4: re-add child then announce ChildAdded from child.
    gRoot.childPresent=true; EnumTree("after_child_add"); RaiseChildAdded();
    printf("STEPS_DONE\n"); fflush(stdout);
}

static LRESULT CALLBACK WndProc(HWND hw,UINT m,WPARAM wp,LPARAM lp){
    if(m==WM_GETOBJECT && (LONG)lp==UiaRootObjectId)
        return UiaReturnRawElementProvider(hw,wp,lp,static_cast<IRawElementProviderSimple*>(&gRoot));
    return DefWindowProcW(hw,m,wp,lp);
}
int WINAPI wWinMain(HINSTANCE inst,HINSTANCE,PWSTR,int){
    if(FAILED(CoInitializeEx(nullptr,COINIT_APARTMENTTHREADED))) return 1;
    // Create the GO coordination event up front so the receiver can reliably open+signal it.
    const DWORD pid=GetCurrentProcessId();
    wchar_t eventName[64]; swprintf_s(eventName,L"OpsToolDay22_Go_%lu",pid);
    HANDLE goEvt=CreateEventW(nullptr,TRUE,FALSE,eventName);
    if(!goEvt || GetLastError()==ERROR_ALREADY_EXISTS) return 4;
    WNDCLASSW c{}; c.hInstance=inst; c.lpfnWndProc=WndProc; c.lpszClassName=kClass;
    if(!RegisterClassW(&c)) return 2;
    wchar_t title[96]; swprintf_s(title,L"OpsTool day22 UIA fixture pid=%lu",(unsigned long)GetCurrentProcessId());
    HWND w=CreateWindowExW(WS_EX_TOOLWINDOW|WS_EX_NOACTIVATE,kClass,title,WS_OVERLAPPEDWINDOW,
        -32000,-32000,420,220,nullptr,nullptr,inst,nullptr);
    if(!w) return 3;
    gRoot.window=gChild.window=w; gRoot.peer=&gChild; gChild.peer=&gRoot;
    wcscpy_s(gChild.name,L"nav-0");
    EnumTree("initial");
    printf("ready class=%ls pid=%lu\n",kClass,(unsigned long)GetCurrentProcessId()); fflush(stdout);
    ShowWindow(w,SW_SHOWNOACTIVATE); UpdateWindow(w);
    // Keep servicing WM_GETOBJECT and COM messages until registration is acknowledged.
    ULONGLONG deadline=GetTickCount64()+10000;
    bool acknowledged=false;
    while(GetTickCount64()<deadline){
        DWORD wait=MsgWaitForMultipleObjects(1,&goEvt,FALSE,50,QS_ALLINPUT);
        if(wait==WAIT_OBJECT_0){ acknowledged=true; break; }
        MSG msg;
        while(PeekMessageW(&msg,nullptr,0,0,PM_REMOVE)){
            TranslateMessage(&msg); DispatchMessageW(&msg);
        }
    }
    if(!acknowledged){
        fprintf(stderr,"FAIL receiver did not acknowledge\n");
        DestroyWindow(w);
        CloseHandle(goEvt);
        CoUninitialize();
        return 5;
    }
    printf("GO_ACK pid=%lu\n",pid); fflush(stdout);
    RunSteps();
    // pump briefly so events flush, then exit
    ULONGLONG t=GetTickCount64(); MSG msg{};
    while(GetTickCount64()-t<1200){ while(PeekMessageW(&msg,nullptr,0,0,PM_REMOVE)){TranslateMessage(&msg);DispatchMessageW(&msg);} Sleep(20); }
    DestroyWindow(w); if(goEvt)CloseHandle(goEvt); CoUninitialize();
    printf("EXIT\n"); fflush(stdout); return 0;
}
