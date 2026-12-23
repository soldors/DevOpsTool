#include "bind_decoder.h"
#include "nls_codec.h"
#include <stdio.h>
#include <string.h>
#include <cmath>
#include <vector>
#include <windows.h>

// All potentially faulting target-memory reads go through these two helpers.
// They are deliberately POD-only so MSVC SEH (/EHa) can unwind safely elsewhere.
static bool safe_read(const void* src, void* dst, size_t n) {
    __try {
        memcpy(dst, src, n);
        return true;
    } __except (EXCEPTION_EXECUTE_HANDLER) {
        return false;
    }
}

bool ocit_safe_read(const void* src, void* dst, size_t n) {
    if (!src || !dst || n == 0) return false;
    return safe_read(src, dst, n);
}

static bool safe_read_indicator(const void* indp, sb2* out) {
    __try {
        *out = *(const sb2*)indp;
        return true;
    } __except (EXCEPTION_EXECUTE_HANDLER) {
        return false;
    }
}

static bool safe_read_alen(const void* alenp, ub2* out) {
    __try {
        *out = *(const ub2*)alenp;
        return true;
    } __except (EXCEPTION_EXECUTE_HANDLER) {
        return false;
    }
}

static bool safe_read_alen32(const void* alenp, ub4* out) {
    __try {
        *out = *(const ub4*)alenp;
        return true;
    } __except (EXCEPTION_EXECUTE_HANDLER) {
        return false;
    }
}

std::string bind_type_name(ub2 dty) {
    switch (dty) {
    case SQLT_CHR: return "CHAR";
    case SQLT_VCS: return "VARCHAR";
    case SQLT_STR: return "STRING";
    case SQLT_AFC: return "CHAR";
    case SQLT_LNG: return "LONG";
    case SQLT_INT: return "INT";
    case SQLT_UIN: return "UINT";
    case SQLT_FLT: return "FLOAT";
    case SQLT_BFLOAT: return "BFLOAT";
    case SQLT_BDOUBLE: return "BDOUBLE";
    case SQLT_NUM: return "NUMBER";
    case SQLT_VNU: return "NUMBER";
    case SQLT_DAT: return "DATE";
    case SQLT_ODT: return "DATE";
    case SQLT_CLOB: return "CLOB";
    case SQLT_BLOB: return "BLOB";
    case SQLT_BFILEE: return "BFILE";
    case SQLT_CFILEE: return "CFILE";
    case SQLT_RSET: return "CURSOR";
    default: return "DTY_" + std::to_string((unsigned)dty);
    }
}

static std::string format_float(double v) {
    char buf[64];
    if (std::isnan(v)) return "NaN";
    if (std::isinf(v)) return v < 0 ? "-Inf" : "Inf";
    snprintf(buf, sizeof(buf), "%.6g", v);
    return std::string(buf);
}

// Oracle NUMBER: first byte exponent/sign, following bytes base-100 digits.
// Positive: first = 193 + exponent (exponent = base-100 digits before point - 1),
// digit = byte - 1. Negative: first = 62 - exponent, digit = 101 - byte.
// Zero is the single byte 0x80.
static std::string decode_oracle_number(const unsigned char* b, size_t n) {
    if (n == 0) return std::string();
    if (n == 1 && b[0] == 0x80) return "0";
    bool negative = (b[0] & 0x80) == 0;
    int exponent;
    if (!negative) exponent = (int)b[0] - 193;
    else exponent = 62 - (int)b[0];
    // Negative Oracle NUMBER values shorter than 21 bytes end with a 0x66 (102)
    // terminator byte that is not part of the base-100 digits.
    size_t effective = n;
    if (negative && effective > 1 && b[effective - 1] == 0x66) --effective;
    if (effective <= 1) return std::string();
    size_t digits = effective - 1;
    if (digits == 0 || digits > 20) return std::string();
    std::string s;
    s.reserve(digits * 2);
    char tmp[8];
    for (size_t i = 1; i < effective; ++i) {
        int d;
        if (!negative) {
            if (b[i] < 1 || b[i] > 100) return std::string();
            d = (int)b[i] - 1;
        } else {
            // Negative base-100 digit d maps to byte 101 - d, so digit zero is
            // stored as 101 (0x65); 102 (0x66) is the terminator stripped above.
            if (b[i] < 1 || b[i] > 101) return std::string();
            d = 101 - (int)b[i];
        }
        if (d < 0 || d > 99) return std::string();
        snprintf(tmp, sizeof(tmp), "%02d", d);
        s += tmp;
    }
    // Decimal point position (in decimal digits) from the left of s.
    int point = (exponent + 1) * 2;
    std::string out;
    if (point <= 0) {
        out = "0.";
        out.append((size_t)(-point), '0');
        out += s;
    } else if (point >= (int)s.size()) {
        out = s;
        out.append((size_t)(point - (int)s.size()), '0');
    } else {
        out = s.substr(0, (size_t)point) + "." + s.substr((size_t)point);
    }
    // Normalize leading zeros (keep one before decimal point).
    size_t nz = 0;
    while (nz + 1 < out.size() && out[nz] == '0' && out[nz + 1] != '.') ++nz;
    if (nz > 0) out.erase(0, nz);
    if (out.find('.') != std::string::npos) {
        while (!out.empty() && out.back() == '0') out.pop_back();
        if (!out.empty() && out.back() == '.') out.pop_back();
    }
    if (out.empty()) out = "0";
    if (negative && out != "0") out.insert(out.begin(), '-');
    return out;
}

static std::string decode_oracle_date(const unsigned char* b, size_t n) {
    if (n < 7) return std::string();
    int century = (int)b[0] - 100;
    int year = (int)b[1] - 100;
    int y = century * 100 + year;
    char buf[64];
    snprintf(buf, sizeof(buf), "%04d-%02d-%02d %02d:%02d:%02d",
             y, (int)b[2], (int)b[3], (int)b[4] - 1, (int)b[5] - 1, (int)b[6] - 1);
    return std::string(buf);
}

std::string decode_bind_value(const BindMeta& bind, ub2 charset) {
    if (!bind.valuep) return "<NULL>";
    if (bind.indp) {
        sb2 ind = 0;
        if (!safe_read_indicator(bind.indp, &ind)) return "<无法读取>";
        if (ind == -1) return "<NULL>";
    }
    const size_t cap = 4096;
    size_t want = 0;
    if (bind.alenp) {
        if (bind.alen32) {
            ub4 alen = 0;
            if (!safe_read_alen32(bind.alenp, &alen)) return "<无法读取>";
            want = (size_t)alen;
        } else {
            ub2 alen = 0;
            if (!safe_read_alen(bind.alenp, &alen)) return "<无法读取>";
            want = (size_t)alen;
        }
    }
    if (want == 0 && bind.value_sz > 0) want = (size_t)bind.value_sz;
    if (want > cap) want = cap;
    unsigned char buf[cap];

    switch (bind.dty) {
    case SQLT_CHR:
    case SQLT_AFC:
    case SQLT_LNG: {
        if (want == 0) return std::string();
        if (!safe_read(bind.valuep, buf, want)) return "<无法读取>";
        size_t n = want;
        while (n > 0 && buf[n - 1] == 0) --n;
        // Fixed-width CHAR pads with spaces; keep interior spaces but trim right.
        if (bind.dty == SQLT_AFC) {
            while (n > 0 && buf[n - 1] == ' ') --n;
        }
        std::string v = utf8_from_oracle(buf, n, charset);
        truncate_utf8(v, cap, nullptr);
        return v;
    }
    case SQLT_STR: {
        // NUL-terminated string: keep only bytes before the first terminator.
        // With an oversized or reused buffer, garbage after the terminator
        // must never leak into the decoded value.
        if (want == 0) return std::string();
        if (!safe_read(bind.valuep, buf, want)) return "<无法读取>";
        bool utf16 = charset == OCI_CHARSET_UTF16 || charset == OCI_CHARSET_AL16UTF16;
        size_t n = 0;
        if (utf16) {
            while (n + 1 < want && !(buf[n] == 0 && buf[n + 1] == 0)) n += 2;
        } else {
            while (n < want && buf[n] != 0) ++n;
        }
        if (n == 0) return std::string();
        std::string v = utf8_from_oracle(buf, n, charset);
        truncate_utf8(v, cap, nullptr);
        return v;
    }
    case SQLT_VCS: {
        // VARCHAR structure: leading native-endian ub2 byte length, then text.
        if (want < 2) return std::string();
        if (!safe_read(bind.valuep, buf, want)) return "<无法读取>";
        ub2 vcsLen = 0;
        memcpy(&vcsLen, buf, sizeof(vcsLen));
        size_t body = (size_t)vcsLen;
        if (body > want - 2) body = want - 2;
        if (body == 0) return std::string();
        std::string v = utf8_from_oracle(buf + 2, body, charset);
        truncate_utf8(v, cap, nullptr);
        return v;
    }
    case SQLT_INT:
    case SQLT_UIN: {
        size_t n = want;
        if (n != 1 && n != 2 && n != 4 && n != 8) n = bind.value_sz > 0 ? (size_t)bind.value_sz : 4;
        if (n > 8) n = 8;
        if (n == 0) return "0";
        if (!safe_read(bind.valuep, buf, n)) return "<无法读取>";
        uint64_t u = 0;
        for (size_t i = 0; i < n; ++i) u |= ((uint64_t)buf[i]) << (8 * i);
        char out[64];
        if (bind.dty == SQLT_INT) {
            int64_t sv = (int64_t)u;
            if (n == 1) sv = (int8_t)u;
            else if (n == 2) sv = (int16_t)u;
            else if (n == 4) sv = (int32_t)u;
            snprintf(out, sizeof(out), "%lld", (long long)sv);
        } else {
            snprintf(out, sizeof(out), "%llu", (unsigned long long)u);
        }
        return std::string(out);
    }
    case SQLT_FLT:
    case SQLT_BFLOAT:
    case SQLT_BDOUBLE: {
        size_t n = bind.dty == SQLT_BDOUBLE ? 8 : 4;
        if (want == 8) n = 8;
        if (want == 4) n = 4;
        if (!safe_read(bind.valuep, buf, n)) return "<无法读取>";
        double v = 0;
        if (n == 4) {
            float f;
            memcpy(&f, buf, 4);
            v = (double)f;
        } else {
            memcpy(&v, buf, 8);
        }
        return format_float(v);
    }
    case SQLT_NUM:
    case SQLT_VNU: {
        size_t n = want;
        if (bind.dty == SQLT_VNU) {
            // OCINumber: 1 length byte + up to 21 NUMBER bytes (22-byte struct).
            if (n > 22) n = 22;
        } else {
            if (n > 21) n = 21;
        }
        if (n == 0) return "0";
        if (!safe_read(bind.valuep, buf, n)) return "<无法读取>";
        if (bind.dty == SQLT_VNU) {
            unsigned lenByte = buf[0];
            if (lenByte >= 1 && lenByte <= 21 && (size_t)lenByte + 1u <= n) {
                std::string v = decode_oracle_number(buf + 1, (size_t)lenByte);
                if (!v.empty()) return v;
            }
        }
        std::string v = decode_oracle_number(buf, n);
        if (v.empty()) {
            char x[64];
            snprintf(x, sizeof(x), "<NUMBER len=%u>", (unsigned)n);
            return std::string(x);
        }
        return v;
    }
    case SQLT_DAT:
    case SQLT_ODT: {
        if (!safe_read(bind.valuep, buf, 7)) return "<无法读取>";
        std::string v = decode_oracle_date(buf, 7);
        return v.empty() ? "<DATE>" : v;
    }
    case SQLT_CLOB:
    case SQLT_BLOB:
    case SQLT_BFILEE:
    case SQLT_CFILEE:
        return "<LOB>";
    case SQLT_RSET:
        return "<CURSOR>";
    default: {
        char x[64];
        snprintf(x, sizeof(x), "<dty=%u, len=%lld>", (unsigned)bind.dty,
                 (long long)(bind.value_sz > 0 ? bind.value_sz : 0));
        return std::string(x);
    }
    }
}
