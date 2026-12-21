// opstool_ociinject_386.exe - tiny 32-bit injection helper used by 64-bit OpsTool
// to load the 32-bit hook DLL into a WOW64 target. It only loads the DLL; the
// hook DLL's own control thread performs the Named Pipe handshake.
#include <windows.h>
#include <tlhelp32.h>
#include <stdio.h>
#include <wchar.h>
int wmain(int argc, wchar_t** argv) {
    SetErrorMode(SEM_FAILCRITICALERRORS | SEM_NOGPFAULTERRORBOX);
    if (argc != 3) {
        fwprintf(stderr, L"usage: opstool_ociinject_386.exe <pid> <dll-path>\n");
        return 1;
    }
    DWORD pid = (DWORD)_wtoi(argv[1]);
    if (pid == 0) return 1;
    const wchar_t* dll = argv[2];

    HANDLE snap = CreateToolhelp32Snapshot(TH32CS_SNAPMODULE | TH32CS_SNAPMODULE32, pid);
    if (snap != INVALID_HANDLE_VALUE) {
        MODULEENTRY32W me{};
        me.dwSize = sizeof(me);
        if (Module32FirstW(snap, &me)) {
            do {
                if (_wcsicmp(me.szModule, L"opstool_ocihook_386.dll") == 0) {
                    CloseHandle(snap);
                    return 0; // already injected: reattach only needs a new boot mapping
                }
            } while (Module32NextW(snap, &me));
        }
        CloseHandle(snap);
    }

    HANDLE proc = OpenProcess(PROCESS_CREATE_THREAD | PROCESS_QUERY_INFORMATION | PROCESS_VM_OPERATION |
                              PROCESS_VM_WRITE | PROCESS_VM_READ | SYNCHRONIZE, FALSE, pid);
    if (!proc) return 2;
    size_t bytes = (wcslen(dll) + 1) * sizeof(wchar_t);
    void* remote = VirtualAllocEx(proc, nullptr, bytes, MEM_COMMIT | MEM_RESERVE, PAGE_READWRITE);
    if (!remote) { CloseHandle(proc); return 3; }
    if (!WriteProcessMemory(proc, remote, dll, bytes, nullptr)) {
        VirtualFreeEx(proc, remote, 0, MEM_RELEASE);
        CloseHandle(proc);
        return 4;
    }
    HMODULE k32 = GetModuleHandleW(L"kernel32.dll");
    FARPROC loadLib = GetProcAddress(k32, "LoadLibraryW");
    if (!loadLib) {
        VirtualFreeEx(proc, remote, 0, MEM_RELEASE);
        CloseHandle(proc);
        return 5;
    }
    HANDLE thread = CreateRemoteThread(proc, nullptr, 0, (LPTHREAD_START_ROUTINE)loadLib, remote, 0, nullptr);
    if (!thread) {
        VirtualFreeEx(proc, remote, 0, MEM_RELEASE);
        CloseHandle(proc);
        return 5;
    }
    DWORD wait = WaitForSingleObject(thread, 15000);
    DWORD code = 0;
    if (wait == WAIT_OBJECT_0) GetExitCodeThread(thread, &code);
    CloseHandle(thread);
    VirtualFreeEx(proc, remote, 0, MEM_RELEASE);
    CloseHandle(proc);
    if (wait != WAIT_OBJECT_0) return 6;
    if (code == 0) return 7;
    return 0;
}
