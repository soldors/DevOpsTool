#include "nls_codec.h"
#include <windows.h>

static bool valid_utf8(const unsigned char* s, size_t n) {
    size_t i = 0;
    while (i < n) {
        unsigned char c = s[i];
        if (c == 0) break;
        size_t extra = 0;
        if (c < 0x80) extra = 0;
        else if ((c & 0xE0) == 0xC0) extra = 1;
        else if ((c & 0xF0) == 0xE0) extra = 2;
        else if ((c & 0xF8) == 0xF0) extra = 3;
        else return false;
        if (i + extra >= n) return false;
        for (size_t k = 1; k <= extra; ++k) {
            if ((s[i + k] & 0xC0) != 0x80) return false;
        }
        i += extra + 1;
    }
    return true;
}

std::string utf8_from_ansi(const void* data, size_t len, unsigned cp) {
    if (!data || len == 0) return std::string();
    if (cp == 0) cp = CP_ACP;
    if (cp == CP_UTF8) return std::string((const char*)data, len);
    int wn = MultiByteToWideChar(cp, 0, (const char*)data, (int)len, nullptr, 0);
    if (wn <= 0) return std::string();
    std::wstring w;
    w.resize((size_t)wn);
    MultiByteToWideChar(cp, 0, (const char*)data, (int)len, &w[0], wn);
    int un = WideCharToMultiByte(CP_UTF8, 0, w.data(), wn, nullptr, 0, nullptr, nullptr);
    if (un <= 0) return std::string();
    std::string out;
    out.resize((size_t)un);
    WideCharToMultiByte(CP_UTF8, 0, w.data(), wn, &out[0], un, nullptr, nullptr);
    return out;
}

std::string utf8_from_oracle(const void* data, size_t len, ub2 charset) {
    if (!data || len == 0) return std::string();
    const unsigned char* raw = (const unsigned char*)data;
    if (charset == OCI_CHARSET_UTF16 || charset == OCI_CHARSET_AL16UTF16) {
        if (len >= 2 && raw[0] == 0xFE && raw[1] == 0xFF) {
            raw += 2; len -= 2;
        } else if (len >= 2 && raw[0] == 0xFF && raw[1] == 0xFE) {
            raw += 2; len -= 2;
        }
        size_t chars = len / 2;
        if (chars == 0) return std::string();
        std::wstring w;
        w.resize(chars);
        for (size_t i = 0; i < chars; ++i) {
            w[i] = (wchar_t)((unsigned)raw[i * 2] | ((unsigned)raw[i * 2 + 1] << 8));
        }
        int un = WideCharToMultiByte(CP_UTF8, 0, w.data(), (int)chars, nullptr, 0, nullptr, nullptr);
        if (un <= 0) return std::string();
        std::string out;
        out.resize((size_t)un);
        WideCharToMultiByte(CP_UTF8, 0, w.data(), (int)chars, &out[0], un, nullptr, nullptr);
        return out;
    }
    if (charset == OCI_CHARSET_AL32UTF8 || charset == OCI_CHARSET_UTF8) {
        size_t n = len;
        while (n > 0 && raw[n - 1] == 0) --n;
        if (valid_utf8(raw, n)) return std::string((const char*)raw, n);
        // Some clients pass bytes that are not actually UTF-8; fall back safely.
        return utf8_from_ansi(raw, n, CP_ACP);
    }
    if (charset == OCI_CHARSET_ZHS16GBK) return utf8_from_ansi(data, len, 936);
    // Unknown/default: be conservative: valid UTF-8 (no NUL padding) passes through,
    // otherwise use the system ANSI code page.
    size_t n = len;
    while (n > 0 && raw[n - 1] == 0) --n;
    if (valid_utf8(raw, n)) return std::string((const char*)raw, n);
    return utf8_from_ansi(raw, n, CP_ACP);
}

void truncate_utf8(std::string& s, size_t maxBytes, bool* truncated) {
    if (truncated) *truncated = false;
    if (s.size() <= maxBytes) return;
    size_t cut = maxBytes;
    while (cut > 0 && ((unsigned char)s[cut] & 0xC0) == 0x80) --cut;
    s.resize(cut);
    if (truncated) *truncated = true;
}

std::string hex_ascii(const unsigned char* data, size_t len) {
    static const char* digits = "0123456789ABCDEF";
    std::string out;
    out.reserve(len * 2);
    for (size_t i = 0; i < len; ++i) {
        out.push_back(digits[data[i] >> 4]);
        out.push_back(digits[data[i] & 15]);
    }
    return out;
}
