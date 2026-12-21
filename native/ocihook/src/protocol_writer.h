#pragma once
#include <stdint.h>
#include <string>
#include <vector>
#include "protocol.h"

inline void put_u8(std::vector<uint8_t>& b, uint8_t v) { b.push_back(v); }
inline void put_u16(std::vector<uint8_t>& b, uint16_t v) {
    b.push_back((uint8_t)(v & 0xFF)); b.push_back((uint8_t)(v >> 8));
}
inline void put_u32(std::vector<uint8_t>& b, uint32_t v) {
    for (int i = 0; i < 4; ++i) b.push_back((uint8_t)((v >> (i * 8)) & 0xFF));
}
inline void put_u64(std::vector<uint8_t>& b, uint64_t v) {
    for (int i = 0; i < 8; ++i) b.push_back((uint8_t)((v >> (i * 8)) & 0xFF));
}
inline void put_i32(std::vector<uint8_t>& b, int32_t v) { put_u32(b, (uint32_t)v); }
inline void put_i64(std::vector<uint8_t>& b, int64_t v) { put_u64(b, (uint64_t)v); }
inline void put_str(std::vector<uint8_t>& b, const std::string& s) {
    uint32_t n = (uint32_t)s.size();
    if (n > OCIT_MAX_BODY) n = OCIT_MAX_BODY;
    put_u32(b, n);
    b.insert(b.end(), s.begin(), s.begin() + n);
}
inline std::vector<uint8_t> make_frame(uint8_t type, uint16_t flags, const std::vector<uint8_t>& body) {
    std::vector<uint8_t> out;
    out.reserve(12 + body.size());
    put_u32(out, OCIT_MAGIC);
    put_u8(out, (uint8_t)OCIT_VERSION);
    put_u8(out, type);
    put_u16(out, flags);
    put_u32(out, (uint32_t)body.size());
    out.insert(out.end(), body.begin(), body.end());
    return out;
}
