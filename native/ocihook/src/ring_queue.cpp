#include "ring_queue.h"
#include <array>
#include <atomic>
#include <mutex>

namespace {
const size_t kSlots = 2048;
std::array<std::vector<uint8_t>, kSlots> g_slots;
size_t g_head = 0;
size_t g_count = 0;
std::mutex g_mu;
std::atomic<uint64_t> g_dropped{0};
}

void queue_push(std::vector<uint8_t>&& frame) {
    std::lock_guard<std::mutex> lock(g_mu);
    if (g_count >= kSlots) {
        g_dropped.fetch_add(1, std::memory_order_relaxed);
        return;
    }
    size_t idx = (g_head + g_count) % kSlots;
    g_slots[idx].swap(frame);
    g_count++;
}

bool queue_pop(std::vector<uint8_t>& out) {
    std::lock_guard<std::mutex> lock(g_mu);
    if (g_count == 0) return false;
    out.swap(g_slots[g_head]);
    g_head = (g_head + 1) % kSlots;
    g_count--;
    return true;
}

size_t queue_size() {
    std::lock_guard<std::mutex> lock(g_mu);
    return g_count;
}

uint64_t queue_dropped() {
    return g_dropped.load(std::memory_order_relaxed);
}

void queue_reset() {
    std::lock_guard<std::mutex> lock(g_mu);
    for (auto& s : g_slots) s.clear();
    g_head = 0;
    g_count = 0;
    g_dropped.store(0, std::memory_order_relaxed);
}
