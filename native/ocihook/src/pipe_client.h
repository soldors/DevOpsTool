#pragma once
#include <windows.h>

// Starts the per-process control thread. The DLL is never unloaded by the hook.
bool pipe_client_start(HMODULE module);
void pipe_client_request_stop();
