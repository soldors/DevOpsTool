#pragma once
#include <string>
#include <stddef.h>
#include "oci_minimal.h"

std::string utf8_from_ansi(const void* data, size_t len, unsigned cp);
std::string utf8_from_oracle(const void* data, size_t len, ub2 charset);
void truncate_utf8(std::string& s, size_t maxBytes, bool* truncated);
std::string hex_ascii(const unsigned char* data, size_t len);
