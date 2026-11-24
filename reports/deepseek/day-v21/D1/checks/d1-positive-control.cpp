// D1 independently-runnable UIA positive control (day-v21 DeepSeek).
// Creates a window root provider with a virtual child fragment, then on a timer raises a sequence of
// UIA events attributable to the CORRECT providers, so an external client can prove non-zero receipt:
//   t1: PropertyChanged(IsEnabled) on child  (VARIANT_TRUE -> VARIANT_FALSE, by value)
//   t2: PropertyChanged(Name) on child        ("nav-0" -> "nav-1", BSTR old/new)
//   t3: StructureChanged ChildRemoved  from ROOT with child RuntimeID
//   t4: StructureChanged ChildAdded    from ROOT with child RuntimeID
//   t5: AutomationFocusChanged on child (event id 20005)
// Prints each raise HRESULT (0x0 = S_OK) and its kind. Window title carries a unique token so the
// client can bind to the exact PID/window. Runs ~6s then auto-closes.
#include <windows.h>
#include <uiautomation.h>
#include <uiautomationcoreapi.h>
#include <cstdio>
#include <cwchar>

static const wchar_t* kClass = L"OpsToolDay21UiaPosCtrl";

class Prov final : public IRawElementProviderSimple,
                   public IRawElementProviderFragment,
                   public IRawElementProviderFragmentRoot {
public:
    explicit Prov(bool isRoot) : root(isRoot) {}
    HWND window{}; Prov* peer{}; int enabled=1; wchar_t name[32]{};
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
        if(id==UIA_NamePropertyId){ o->vt=VT_BSTR; o->bstrVal=SysAllocString(root?L"posctrl root":name); }
        else if(id==UIA_ControlTypePropertyId){ o->vt=VT_I4; o->lVal=root?UIA_WindowControlTypeId:UIA_ButtonControlTypeId; }
        else if(id==UIA_IsEnabledPropertyId){ o->vt=VT_BOOL; o->boolVal=enabled?VARIANT_TRUE:VARIANT_FALSE; }
        else if(id==UIA_IsContentElementPropertyId||id==UIA_IsControlElementPropertyId){ o->vt=VT_BOOL; o->boolVal=VARIANT_TRUE; }
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE get_HostRawElementProvider(IRawElementProviderSimple** o) override {
        *o=nullptr; return root?UiaHostProviderFromHwnd(window,o):S_OK;
    }
    HRESULT STDMETHODCALLTYPE Navigate(NavigateDirection d, IRawElementProviderFragment** o) override {
        *o=nullptr;
        if((root&&(d==NavigateDirection_FirstChild||d==NavigateDirection_LastChild))||(!root&&d==NavigateDirection_Parent)){ peer->AddRef(); *o=static_cast<IRawElementProviderFragment*>(peer);} 
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE GetRuntimeId(SAFEARRAY** o) override {
        *o=nullptr; if(root) return S_OK;
        SAFEARRAY* a=SafeArrayCreateVector(VT_I4,0,2); if(!a) return E_OUTOFMEMORY;
        LONG v[]={UiaAppendRuntimeId,42};
        for(LONG i=0;i<2;i++){ HRESULT hr=SafeArrayPutElement(a,&i,&v[i]); if(FAILED(hr)){SafeArrayDestroy(a);return hr;} }
        *o=a; return S_OK;
    }
    HRESULT STDMETHODCALLTYPE get_BoundingRectangle(UiaRect* o) override {
        RECT r{}; GetWindowRect(window,&r);
        *o=root?UiaRect{(double)r.left,(double)r.top,(double)(r.right-r.left),(double)(r.bottom-r.top)}
               :UiaRect{(double)(r.left+20),(double)(r.top+50),100.0,26.0};
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE GetEmbeddedFragmentRoots(SAFEARRAY** o) override { *o=nullptr; return S_OK; }
    HRESULT STDMETHODCALLTYPE SetFocus() override { ::SetFocus(window); return S_OK; }
    HRESULT STDMETHODCALLTYPE get_FragmentRoot(IRawElementProviderFragmentRoot** o) override {
        Prov* owner=root?this:peer; owner->AddRef(); *o=static_cast<IRawElementProviderFragmentRoot*>(owner); return S_OK;
    }
    HRESULT STDMETHODCALLTYPE ElementProviderFromPoint(double x,double y,IRawElementProviderFragment** o) override {
        UiaRect b{}; peer->get_BoundingRectangle(&b);
        Prov* hit=(x>=b.left&&x<b.left+b.width&&y>=b.top&&y<b.top+b.height)?peer:this; hit->AddRef();
        *o=static_cast<IRawElementProviderFragment*>(hit); return S_OK;
    }
    HRESULT STDMETHODCALLTYPE GetFocus(IRawElementProviderFragment** o) override { *o=nullptr; return S_OK; }
private: const bool root; LONG refs{1};
};
static Prov gRoot(true), gChild(false);

static void RaiseStep(int step){
    printf("clientslistening=%d\n",(int)UiaClientsAreListening()); fflush(stdout);
    IRawElementProviderSimple* childSimple=static_cast<IRawElementProviderSimple*>(&gChild);
    IRawElementProviderSimple* rootSimple=static_cast<IRawElementProviderSimple*>(&gRoot);
    int ridBuf[2]={UiaAppendRuntimeId,42};
    switch(step){
    case 1:{ VARIANT o,n; VariantInit(&o);VariantInit(&n);
        o.vt=VT_BOOL;o.boolVal=VARIANT_TRUE; n.vt=VT_BOOL;n.boolVal=VARIANT_FALSE;
        HRESULT hr=UiaRaiseAutomationPropertyChangedEvent(childSimple,UIA_IsEnabledPropertyId,o,n);
        printf("step1 property_IsEnabled hr=0x%08lx old=%d new=%d\n",(unsigned long)hr,(int)o.boolVal,(int)n.boolVal);} break;
    case 2:{ VARIANT o,n; VariantInit(&o);VariantInit(&n);
        o.vt=VT_BSTR;o.bstrVal=SysAllocString(L"nav-0"); n.vt=VT_BSTR;n.bstrVal=SysAllocString(L"nav-1");
        HRESULT hr=UiaRaiseAutomationPropertyChangedEvent(childSimple,UIA_NamePropertyId,o,n);
        printf("step2 property_Name hr=0x%08lx\n",(unsigned long)hr); VariantClear(&o);VariantClear(&n);} break;
    case 3:{ HRESULT hr=UiaRaiseStructureChangedEvent(rootSimple,StructureChangeType_ChildRemoved,ridBuf,2);
        printf("step3 structure_ChildRemoved(from root) hr=0x%08lx rt=[%d,%d]\n",(unsigned long)hr,ridBuf[0],ridBuf[1]);} break;
    case 4:{ HRESULT hr=UiaRaiseStructureChangedEvent(rootSimple,StructureChangeType_ChildAdded,ridBuf,2);
        printf("step4 structure_ChildAdded(from root) hr=0x%08lx rt=[%d,%d]\n",(unsigned long)hr,ridBuf[0],ridBuf[1]);} break;
    case 5:{ HRESULT hr=UiaRaiseAutomationEvent(childSimple,UIA_AutomationFocusChangedEventId);
        printf("step5 automation_FocusChanged hr=0x%08lx\n",(unsigned long)hr);} break;
    }
    fflush(stdout);
}

static LRESULT CALLBACK WndProc(HWND hw,UINT m,WPARAM wp,LPARAM lp){
    if(m==WM_GETOBJECT && (LONG)lp==UiaRootObjectId)
        return UiaReturnRawElementProvider(hw,wp,lp,static_cast<IRawElementProviderSimple*>(&gRoot));
    if(m==WM_CREATE) SetTimer(hw,1,500,nullptr);
    if(m==WM_TIMER){ static int tick=0; tick++; if(tick>=6 && tick<=10) RaiseStep(tick-5); }
    if(m==WM_DESTROY) PostQuitMessage(0);
    return DefWindowProcW(hw,m,wp,lp);
}

int WINAPI wWinMain(HINSTANCE inst,HINSTANCE,PWSTR,int){
    if(FAILED(CoInitializeEx(nullptr,COINIT_APARTMENTTHREADED))) return 1;
    WNDCLASSW c{}; c.hInstance=inst; c.lpfnWndProc=WndProc; c.lpszClassName=kClass;
    if(!RegisterClassW(&c)) return 2;
    wchar_t title[96]; DWORD pid=GetCurrentProcessId();
    swprintf_s(title,L"OpsTool day21 UIA positive control pid=%lu",(unsigned long)pid);
    HWND w=CreateWindowW(kClass,title,WS_OVERLAPPEDWINDOW,CW_USEDEFAULT,CW_USEDEFAULT,420,220,nullptr,nullptr,inst,nullptr);
    if(!w) return 3;
    gRoot.window=gChild.window=w; gRoot.peer=&gChild; gChild.peer=&gRoot;
    wcscpy_s(gChild.name,L"nav-0");
    printf("ready class=%ls title=%ls pid=%lu\n",kClass,title,(unsigned long)pid); fflush(stdout);
    ShowWindow(w,SW_SHOWNOACTIVATE); UpdateWindow(w);
    // auto-exit after ~6s (enough for 5 steps * 400ms + margin)
    ULONGLONG start=GetTickCount64();
    MSG msg{};
    while(GetMessageW(&msg,nullptr,0,0)>0){
        TranslateMessage(&msg); DispatchMessageW(&msg);
        if(GetTickCount64()-start>9000) break;
    }
    DestroyWindow(w); CoUninitialize(); return 0;
}



