#include <windows.h>
#include <uiautomation.h>

class TestProvider final : public IRawElementProviderSimple,
                           public IRawElementProviderFragment,
                           public IRawElementProviderFragmentRoot {
public:
    explicit TestProvider(bool isRoot) : root(isRoot) {}
    HWND window{};
    TestProvider* peer{};

    HRESULT STDMETHODCALLTYPE QueryInterface(REFIID id, void** out) override {
        *out = nullptr;
        if (id == __uuidof(IUnknown) || id == __uuidof(IRawElementProviderSimple))
            *out = static_cast<IRawElementProviderSimple*>(this);
        else if (id == __uuidof(IRawElementProviderFragment))
            *out = static_cast<IRawElementProviderFragment*>(this);
        else if (root && id == __uuidof(IRawElementProviderFragmentRoot))
            *out = static_cast<IRawElementProviderFragmentRoot*>(this);
        if (!*out) return E_NOINTERFACE;
        AddRef();
        return S_OK;
    }

    ULONG STDMETHODCALLTYPE AddRef() override { return InterlockedIncrement(&refs); }
    ULONG STDMETHODCALLTYPE Release() override { return InterlockedDecrement(&refs); }

    HRESULT STDMETHODCALLTYPE get_ProviderOptions(ProviderOptions* out) override {
        *out = ProviderOptions_ServerSideProvider;
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE GetPatternProvider(PATTERNID, IUnknown** out) override {
        *out = nullptr;
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE GetPropertyValue(PROPERTYID id, VARIANT* out) override {
        VariantInit(out);
        if (id == UIA_NamePropertyId) {
            out->bstrVal = SysAllocString(root ? L"OpsTool UIA proof root" : L"OpsTool virtual navigation proof");
            if (!out->bstrVal) return E_OUTOFMEMORY;
            out->vt = VT_BSTR;
        } else if (id == UIA_ControlTypePropertyId) {
            out->vt = VT_I4;
            out->lVal = root ? UIA_WindowControlTypeId : UIA_ButtonControlTypeId;
        } else if (id == UIA_IsContentElementPropertyId || id == UIA_IsControlElementPropertyId) {
            out->vt = VT_BOOL;
            out->boolVal = VARIANT_TRUE;
        }
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE get_HostRawElementProvider(IRawElementProviderSimple** out) override {
        *out = nullptr;
        return root ? UiaHostProviderFromHwnd(window, out) : S_OK;
    }

    HRESULT STDMETHODCALLTYPE Navigate(NavigateDirection direction, IRawElementProviderFragment** out) override {
        *out = nullptr;
        if ((root && (direction == NavigateDirection_FirstChild || direction == NavigateDirection_LastChild)) ||
            (!root && direction == NavigateDirection_Parent)) {
            peer->AddRef();
            *out = static_cast<IRawElementProviderFragment*>(peer);
        }
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE GetRuntimeId(SAFEARRAY** out) override {
        *out = nullptr;
        if (root) return S_OK;
        SAFEARRAY* ids = SafeArrayCreateVector(VT_I4, 0, 2);
        if (!ids) return E_OUTOFMEMORY;
        LONG values[] = { UiaAppendRuntimeId, 42 };
        for (LONG i = 0; i < 2; ++i) {
            HRESULT hr = SafeArrayPutElement(ids, &i, &values[i]);
            if (FAILED(hr)) {
                SafeArrayDestroy(ids);
                return hr;
            }
        }
        *out = ids;
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE get_BoundingRectangle(UiaRect* out) override {
        RECT bounds{};
        GetWindowRect(window, &bounds);
        *out = root
            ? UiaRect{double(bounds.left), double(bounds.top), double(bounds.right - bounds.left), double(bounds.bottom - bounds.top)}
            : UiaRect{double(bounds.left + 20), double(bounds.top + 50), 100.0, 26.0};
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE GetEmbeddedFragmentRoots(SAFEARRAY** out) override {
        *out = nullptr;
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE SetFocus() override {
        ::SetFocus(window);
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE get_FragmentRoot(IRawElementProviderFragmentRoot** out) override {
        TestProvider* owner = root ? this : peer;
        owner->AddRef();
        *out = static_cast<IRawElementProviderFragmentRoot*>(owner);
        return S_OK;
    }

    HRESULT STDMETHODCALLTYPE ElementProviderFromPoint(double x, double y, IRawElementProviderFragment** out) override {
        UiaRect bounds{};
        peer->get_BoundingRectangle(&bounds);
        TestProvider* hit = (x >= bounds.left && x < bounds.left + bounds.width && y >= bounds.top && y < bounds.top + bounds.height) ? peer : this;
        hit->AddRef();
        *out = static_cast<IRawElementProviderFragment*>(hit);
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE GetFocus(IRawElementProviderFragment** out) override {
        *out = nullptr;
        return S_OK;
    }
private:
    const bool root;
    LONG refs{1}; // The fixture holds both providers for the process lifetime.
};

static TestProvider root(true);
static TestProvider child(false);

static LRESULT CALLBACK WindowProc(HWND hwnd, UINT message, WPARAM wp, LPARAM lp) {
    if (message == WM_GETOBJECT && static_cast<LONG>(lp) == UiaRootObjectId) {
        return UiaReturnRawElementProvider(hwnd, wp, lp, static_cast<IRawElementProviderSimple*>(&root));
    }
    if (message == WM_DESTROY) {
        UiaReturnRawElementProvider(hwnd, 0, 0, nullptr);
        PostQuitMessage(0);
        return 0;
    }
    return DefWindowProcW(hwnd, message, wp, lp);
}

int WINAPI wWinMain(HINSTANCE instance, HINSTANCE, PWSTR, int) {
    if (FAILED(CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED))) return 1;
    WNDCLASSW cls{};
    cls.hInstance = instance;
    cls.lpfnWndProc = WindowProc;
    cls.lpszClassName = L"OpsToolV11UIAReference";
    if (!RegisterClassW(&cls)) return 2;
    HWND window = CreateWindowW(cls.lpszClassName, L"UIA proof host", WS_OVERLAPPEDWINDOW,
        CW_USEDEFAULT, CW_USEDEFAULT, 400, 200, nullptr, nullptr, instance, nullptr);
    if (!window) return 3;
    root.window = child.window = window;
    root.peer = &child;
    child.peer = &root;
    CreateWindowW(L"EDIT", L"", WS_CHILD | WS_VISIBLE, 20, 90, 120, 20, window, nullptr, instance, nullptr);
    ShowWindow(window, SW_SHOWNOACTIVATE);
    MSG msg{};
    while (GetMessageW(&msg, nullptr, 0, 0) > 0) {
        TranslateMessage(&msg);
        DispatchMessageW(&msg);
    }
    CoUninitialize();
    return 0;
}
