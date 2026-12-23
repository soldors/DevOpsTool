#pragma once
#include <string>
#include <stdint.h>
#include "oci_minimal.h"

struct BindMeta {
    std::string name;
    ub2 dty;
    void* valuep;
    int64_t value_sz;
    void* indp;
    const void* alenp;
    bool alen32 = false;
    ub2* rcodep;
    ub4 mode;
};

std::string bind_type_name(ub2 dty);
// Reads through SEH-protected helpers only. Never calls into oci.dll.
std::string decode_bind_value(const BindMeta& bind, ub2 charset);
bool ocit_safe_read(const void* src, void* dst, size_t n);
