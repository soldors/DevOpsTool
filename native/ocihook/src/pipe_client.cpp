#include "pipe_client.h"
#include "hooks_oci.h"
#include "protocol.h"
#include "protocol_writer.h"
#include "ring_queue.h"
#include "stmt_table.h"
#include <windows.h>
#include <stdio.h>
#include <vector>
#include <string>
#include <atomic>

namespace {
std::atomic<bool> g_stop{false};
HANDLE g_thread = nullptr;

bool write_all(HANDLE pipe, const uint8_t* data, size_t len) {
    size_t off = 0;
    while (off < len) {
        DWORD written = 0;
        if (!WriteFile(pipe, data + off, (DWORD)(len - off), &written, nullptr) || written == 0) return false;
        off += written;
    }
    return true;
}

bool read_exact(HANDLE pipe, void* buf, size_t n) {
    size_t off = 0;
    while (off < n) {
        DWORD got = 0;
        if (!ReadFile(pipe, (uint8_t*)buf + off, (DWORD)(n - off), &got, nullptr) || got == 0) return false;
        off += got;
    }
    return true;
}

bool send_hello(HANDLE pipe) {
    std::vector<uint8_t> body;
    put_u32(body, OCIT_VERSION);
    put_u32(body, hooks_arch_id());
    put_u32(body, (uint32_t)GetCurrentProcessId());
    put_u32(body, 0);
    std::vector<uint8_t> f = make_frame(OCIT_HELLO, 0, body);
    return write_all(pipe, f.data(), f.size());
}

bool send_heartbeat(HANDLE pipe) {
    std::vector<uint8_t> body;
    put_i64(body, (int64_t)hooks_unix_ns());
    put_u64(body, queue_dropped());
    std::vector<uint8_t> f = make_frame(OCIT_HEARTBEAT, 0, body);
    return write_all(pipe, f.data(), f.size());
}

bool drain_queue(HANDLE pipe, bool* wroteAny) {
    std::vector<uint8_t> frame;
    bool any = false;
    int guard = 0;
    while (queue_pop(frame) && guard++ < 512) {
        if (!write_all(pipe, frame.data(), frame.size())) return false;
        any = true;
    }
    if (wroteAny) *wroteAny = any;
    return true;
}

// The event pipe is DLL -> OpsTool (write only here). Commands come from the
// separate control pipe (read only here). Keeping ReadFile and WriteFile on
// distinct synchronous handles avoids the kernel serializing a blocking read
// against every heartbeat/event write.
void serve(HANDLE pipe, HANDLE control) {
    ULONGLONG lastWrite = GetTickCount64();
    for (;;) {
        if (g_stop.load()) return;
        bool wrote = false;
        if (!drain_queue(pipe, &wrote)) return;
        if (wrote) lastWrite = GetTickCount64();
        DWORD avail = 0;
        if (!PeekNamedPipe(control, nullptr, 0, nullptr, &avail, nullptr)) return;
        if (avail >= sizeof(OcitHeader)) {
            OcitHeader h{};
            if (!read_exact(control, &h, sizeof(h))) return;
            if (h.magic != OCIT_MAGIC || h.version != OCIT_VERSION || h.bodyLen > OCIT_MAX_BODY) return;
            std::vector<uint8_t> body(h.bodyLen);
            if (h.bodyLen && !read_exact(control, body.data(), h.bodyLen)) return;
            if (h.frameType == OCIT_CMD_STOP) {
                hooks_set_recording(false);
                state_clear_all();
                queue_reset();
                return;
            }
            if (h.frameType == OCIT_CMD_START) {
                hooks_set_recording(true);
            } else if (h.frameType == OCIT_CMD_PING) {
                if (!send_heartbeat(pipe)) return;
                lastWrite = GetTickCount64();
            }
        }
        // Idle keepalive: there may be no SQL frames for a long time. Send a
        // heartbeat every two seconds even when the target is completely idle.
        if (GetTickCount64() - lastWrite >= 2000) {
            if (!send_heartbeat(pipe)) return;
            lastWrite = GetTickCount64();
        }
        Sleep(15);
    }
}

DWORD WINAPI control_main(LPVOID) {
    wchar_t bootName[96];
    _snwprintf_s(bootName, _countof(bootName), _TRUNCATE, L"Local\\OpsTool.OCIBoot.%lu", GetCurrentProcessId());
    uint64_t lastGeneration = 0;
    bool installed = false;
    while (!g_stop.load()) {
        HANDLE map = OpenFileMappingW(FILE_MAP_READ, FALSE, bootName);
        if (map) {
            std::vector<uint8_t> config;
            const OcitBoot* boot = nullptr;
            HANDLE view = nullptr;
            HANDLE h = map;
            view = MapViewOfFile(h, FILE_MAP_READ, 0, 0, sizeof(OcitBoot));
            if (view) boot = (const OcitBoot*)view;
            bool want = false;
            uint64_t gen = 0;
            wchar_t pipeName[257] = {0};
            if (boot && boot->magic == OCIT_BOOT_MAGIC && boot->version == OCIT_BOOT_VERSION &&
                boot->protocol == OCIT_VERSION && boot->generation != 0 &&
                boot->generation != lastGeneration && boot->pipeNameChars > 0 && boot->pipeNameChars < 256) {
                gen = boot->generation;
                size_t n = boot->pipeNameChars;
                for (size_t i = 0; i < n; ++i) pipeName[i] = boot->pipeName[i];
                pipeName[n] = 0;
                want = true;
            }
            if (view) UnmapViewOfFile(view);
            CloseHandle(h);
            if (want) {
                lastGeneration = gen;
                if (!installed) installed = hooks_install_once();
                if (installed) {
                    wchar_t controlName[260];
                    _snwprintf_s(controlName, _countof(controlName), _TRUNCATE, L"%ls.ctl", pipeName);
                    HANDLE pipe = CreateFileW(pipeName, GENERIC_WRITE, 0, nullptr,
                                              OPEN_EXISTING, 0, nullptr);
                    if (pipe != INVALID_HANDLE_VALUE) {
                        HANDLE control = CreateFileW(controlName, GENERIC_READ, 0, nullptr,
                                                     OPEN_EXISTING, 0, nullptr);
                        if (control != INVALID_HANDLE_VALUE) {
                            queue_reset();
                            state_clear_all();
                            hooks_set_recording(true);
                            bool ok = send_hello(pipe);
                            if (ok) serve(pipe, control);
                            CloseHandle(control);
                        }
                        hooks_set_recording(false);
                        state_clear_all();
                        queue_reset();
                        CloseHandle(pipe);
                    }
                }
            }
        }
        Sleep(80);
    }
    return 0;
}
} // namespace

bool pipe_client_start(HMODULE) {
    if (g_thread) return true;
    g_stop.store(false);
    g_thread = CreateThread(nullptr, 0, control_main, nullptr, 0, nullptr);
    return g_thread != nullptr;
}

void pipe_client_request_stop() { g_stop.store(true); }
