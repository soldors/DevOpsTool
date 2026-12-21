#pragma once
#include <stdint.h>
#include <string>

// Installs MinHook hooks on every available export of the already-loaded oci.dll.
// Returns true if at least one hook was installed.
bool hooks_install_once();
void hooks_set_recording(bool on);
bool hooks_recording();
uint32_t hooks_arch_id();
uint64_t hooks_unix_ns();
uint64_t hooks_qpc_us(int64_t* state);
