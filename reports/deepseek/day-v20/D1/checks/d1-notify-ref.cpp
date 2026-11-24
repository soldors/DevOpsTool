// D1 known-correct native call reference for UiaRaiseAutomationPropertyChangedEvent.
// Calls the property-changed API with VARIANTs passed BY VALUE (correct ABI) for a BOOL
// (VARIANT_TRUE = -1) and a BSTR, plus the structure-changed API, and prints the HRESULTs and
// the reported VARIANT layout (sizeof/offsetof) so the Go implementation can be compared.
// A single IRawElementProviderSimple is provided via UiaHostProviderFromHwnd so the API has a
// valid provider to attribute the event to (no external client is attached; return code only).
#include <windows.h>
#include <uiautomation.h>
#include <uiautomationcoreapi.h>
#include <cstdio>

int main() {
    CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);
    printf("xarch=%s sizeof(VARIANT)=%zu\n",
#ifdef _WIN64
        "x64",
#else
        "x86",
#endif
        sizeof(VARIANT));
    printf("offset boolVal=%zu offset bstrVal=%zu VARIANT_TRUE=%d\n",
        offsetof(VARIANT, boolVal), offsetof(VARIANT, bstrVal), (int)VARIANT_TRUE);

    // Host element provider from a hidden window so the API has a real IRawElementProviderSimple.
    HWND hwnd = CreateWindowExW(0, L"STATIC", L"d1", WS_OVERLAPPED, 0, 0, 50, 50, nullptr, nullptr, nullptr, nullptr);
    IRawElementProviderSimple* provider = nullptr;
    HRESULT hprov = hwnd ? UiaHostProviderFromHwnd(hwnd, &provider) : E_FAIL;
    printf("host_provider_hr=0x%08lx provider=%p\n", (unsigned long)hprov, (void*)provider);

    // BOOL property change: old VARIANT_TRUE -> new VARIANT_FALSE, by value.
    VARIANT oldV; VariantInit(&oldV); oldV.vt = VT_BOOL; oldV.boolVal = VARIANT_TRUE;
    VARIANT newV; VariantInit(&newV); newV.vt = VT_BOOL; newV.boolVal = VARIANT_FALSE;
    HRESULT hrBool = UiaRaiseAutomationPropertyChangedEvent(provider, UIA_IsEnabledPropertyId, oldV, newV);
    printf("raise_bool_hr=0x%08lx old=%d new=%d\n", (unsigned long)hrBool, (int)oldV.boolVal, (int)newV.boolVal);

    // BSTR name change: SysAllocString lifetime.
    VARIANT oldN; VariantInit(&oldN); oldN.vt = VT_BSTR; oldN.bstrVal = SysAllocString(L"旧名");
    VARIANT newN; VariantInit(&newN); newN.vt = VT_BSTR; newN.bstrVal = SysAllocString(L"新名");
    HRESULT hrName = UiaRaiseAutomationPropertyChangedEvent(provider, UIA_NamePropertyId, oldN, newN);
    printf("raise_name_hr=0x%08lx\n", (unsigned long)hrName);
    VariantClear(&oldN); VariantClear(&newN);

    // Structure changed on the root provider.
    int rt[]={UiaAppendRuntimeId,0};
    HRESULT hrStruct = UiaRaiseStructureChangedEvent(provider, StructureChangeType_ChildrenInvalidated, rt, 2);
    printf("raise_structure_hr=0x%08lx\n", (unsigned long)hrStruct);

    if (provider) provider->Release();
    if (hwnd) DestroyWindow(hwnd);
    CoUninitialize();
    return 0;
}


