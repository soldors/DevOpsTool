#include <windows.h>
#include "pipe_client.h"

BOOL WINAPI DllMain(HINSTANCE instance, DWORD reason, LPVOID) {
    switch (reason) {
    case DLL_PROCESS_ATTACH:
        DisableThreadLibraryCalls(instance);
        // Never do hook work or blocking I/O under the loader lock.
        pipe_client_start(instance);
        break;
    case DLL_PROCESS_DETACH:
        // Stopping trace never unloads this DLL. If the process is exiting or
        // explicitly unloads the module, only ask the control thread to stop.
        pipe_client_request_stop();
        break;
    }
    return TRUE;
}
