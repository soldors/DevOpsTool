#pragma once
#include <stdint.h>
#include <vector>

// Fixed 2048-slot bounded queue. Producers (OCI hook threads) never block.
void queue_push(std::vector<uint8_t>&& frame);
bool queue_pop(std::vector<uint8_t>& out);
size_t queue_size();
uint64_t queue_dropped();
void queue_reset();
