#include "hooks_oci.h"
#include "bind_decoder.h"
#include "nls_codec.h"
#include "protocol.h"
#include "protocol_writer.h"
#include "stmt_table.h"
#include "ring_queue.h"
#include "oci_minimal.h"
#include "MinHook.h"
#include <windows.h>
#include <atomic>
#include <string>
#include <vector>
#include <mutex>
#include <stdio.h>

namespace {

std::atomic<bool> g_recording{false};
std::atomic<uint64_t> g_seq{1};
std::mutex g_initMu;
bool g_initialized = false;
thread_local int t_hookDepth = 0;

struct Guard {
    bool entered;
    Guard() : entered(false) {
        if (t_hookDepth == 0) { t_hookDepth = 1; entered = true; }
        else { t_hookDepth++; }
    }
    ~Guard() { t_hookDepth--; }
};

struct Api {
    fn_OCIEnvCreate OCIEnvCreate = nullptr;
    fn_OCIEnvNlsCreate OCIEnvNlsCreate = nullptr;
    fn_OCILogon OCILogon = nullptr;
    fn_OCILogon2 OCILogon2 = nullptr;
    fn_OCIServerAttach OCIServerAttach = nullptr;
    fn_OCISessionBegin OCISessionBegin = nullptr;
    fn_OCIStmtPrepare OCIStmtPrepare = nullptr;
    fn_OCIStmtPrepare2 OCIStmtPrepare2 = nullptr;
    fn_OCIBindByName OCIBindByName = nullptr;
    fn_OCIBindByName2 OCIBindByName2 = nullptr;
    fn_OCIBindByPos OCIBindByPos = nullptr;
    fn_OCIBindByPos2 OCIBindByPos2 = nullptr;
    fn_OCIStmtExecute OCIStmtExecute = nullptr;
    fn_OCIStmtFetch OCIStmtFetch = nullptr;
    fn_OCIStmtFetch2 OCIStmtFetch2 = nullptr;
    fn_OCITransCommit OCITransCommit = nullptr;
    fn_OCITransRollback OCITransRollback = nullptr;
    fn_OCIHandleFree OCIHandleFree = nullptr;
    fn_OCIStmtRelease OCIStmtRelease = nullptr;
    fn_OCIErrorGet OCIErrorGet = nullptr;
    fn_OCIAttrGet OCIAttrGet = nullptr;
};
Api g_api;

uint64_t qpc_now_us(int64_t* startQpc) {
    static LARGE_INTEGER freq = [] { LARGE_INTEGER f; QueryPerformanceFrequency(&f); return f; }();
    LARGE_INTEGER now;
    QueryPerformanceCounter(&now);
    if (startQpc) {
        LARGE_INTEGER s; s.QuadPart = *startQpc;
        uint64_t delta = (uint64_t)(now.QuadPart - s.QuadPart);
        return freq.QuadPart > 0 ? delta * 1000000ull / (uint64_t)freq.QuadPart : 0;
    }
    return freq.QuadPart > 0 ? (uint64_t)now.QuadPart * 1000000ull / (uint64_t)freq.QuadPart : 0;
}

void enqueue_fetch(void* stmt, const FetchSnapshot& f) {
    if (!f.pending) return;
    std::vector<uint8_t> body;
    put_u64(body, f.execSeq);
    put_u64(body, (uint64_t)(uintptr_t)stmt);
    put_i64(body, f.rowCount);
    put_u64(body, f.fetchUs);
    put_i64(body, (int64_t)hooks_unix_ns());
    queue_push(make_frame(OCIT_FETCH_DONE, 0, body));
}

void flush_fetch(void* stmt) {
    if (!stmt) return;
    FetchSnapshot f = state_take_fetch(stmt);
    if (f.pending) enqueue_fetch(stmt, f);
}

static bool looks_utf16le_ascii(const unsigned char* p, size_t n) {
    if (n < 4 || (n & 1u)) return false;
    bool nonzero = false;
    for (size_t i = 0; i + 1 < n; i += 2) {
        if (p[i + 1] != 0) return false;
        if (p[i] != 0) nonzero = true;
    }
    return nonzero;
}

void record_bind_prepared(void* stmt, const void* namePtr, int nameLen, ub2 dty, void* valuep,
                          sb8 value_sz, void* indp, const void* alenp, bool alen32, ub2* rcodep, ub4 mode, ub4 position) {
    if (!stmt) return;
    BindMeta b;
    ub2 charset = state_stmt_charset(stmt);
    if (namePtr && nameLen != 0) {
        char tmp[512];
        int copied = 0;
        bool utf16Mode = charset == OCI_CHARSET_UTF16 || charset == OCI_CHARSET_AL16UTF16;
        if (nameLen < 0) {
            // Null-terminated placeholder. Peek the UTF-16LE byte pattern first
            // so a UTF-16 terminator pair (00 00) is not mistaken for a single NUL.
            if (!utf16Mode) {
                unsigned char peek[4] = {0, 0, 0, 0};
                if (ocit_safe_read(namePtr, peek, sizeof(peek)) && peek[1] == 0 && peek[3] == 0 && peek[0] != 0)
                    utf16Mode = true;
            }
            if (utf16Mode) {
                while (copied + 2 <= (int)sizeof(tmp)) {
                    unsigned char pair[2] = {0, 0};
                    if (!ocit_safe_read((const char*)namePtr + copied, pair, 2)) break;
                    if (pair[0] == 0 && pair[1] == 0) break;
                    tmp[copied++] = (char)pair[0];
                    tmp[copied++] = (char)pair[1];
                }
            } else {
                while (copied < (int)sizeof(tmp)) {
                    char ch = 0;
                    if (!ocit_safe_read((const char*)namePtr + copied, &ch, 1) || ch == 0) break;
                    tmp[copied++] = ch;
                }
            }
        } else {
            copied = nameLen > (int)sizeof(tmp) ? (int)sizeof(tmp) : nameLen;
            if (!ocit_safe_read(namePtr, tmp, (size_t)copied)) copied = 0;
        }
        if (copied > 0) {
            if (!utf16Mode && looks_utf16le_ascii((const unsigned char*)tmp, (size_t)copied)) utf16Mode = true;
            size_t n = (size_t)copied;
            std::string name;
            if (utf16Mode) {
                name = utf8_from_oracle(tmp, n, OCI_CHARSET_UTF16);
            } else {
                while (n > 0 && tmp[n - 1] == 0) --n;
                name = utf8_from_oracle(tmp, n, charset);
            }
            while (!name.empty() && name.back() == '\0') name.pop_back();
            b.name = name;
        }
    }
    if (b.name.empty() && position > 0) b.name = ":" + std::to_string(position);
    b.dty = dty;
    b.valuep = valuep;
    b.value_sz = (int64_t)value_sz;
    b.indp = indp;
    b.alenp = alenp;
    b.alen32 = alen32;
    b.rcodep = rcodep;
    b.mode = mode;
    state_bind(stmt, b);
}

// --- OCI detours -----------------------------------------------------------

sword __cdecl Hook_OCIEnvCreate(OCIEnv** envpp, ub4 mode, dvoid* ctxp,
    dvoid* (*malocfp)(dvoid*, size_t), dvoid* (*ralocfp)(dvoid*, dvoid*, size_t),
    void (*mfreefp)(dvoid*, dvoid*), size_t xtramemsz, dvoid** usrmempp) {
    Guard g;
    fn_OCIEnvCreate orig = g_api.OCIEnvCreate;
    if (!orig) return OCI_ERROR;
    sword rc = orig(envpp, mode, ctxp, malocfp, ralocfp, mfreefp, xtramemsz, usrmempp);
    if ((rc == OCI_SUCCESS || rc == OCI_SUCCESS_WITH_INFO) && g_recording.load()) {
        OCIEnv* env = nullptr;
        if (envpp && ocit_safe_read(envpp, &env, sizeof(env))) state_record_env(env, 0, 0);
    }
    return rc;
}

sword __cdecl Hook_OCIEnvNlsCreate(OCIEnv** envpp, ub4 mode, dvoid* ctxp,
    dvoid* (*malocfp)(dvoid*, size_t), dvoid* (*ralocfp)(dvoid*, dvoid*, size_t),
    void (*mfreefp)(dvoid*, dvoid*), size_t xtramemsz, dvoid** usrmempp, ub2 charset, ub2 ncharset) {
    Guard g;
    fn_OCIEnvNlsCreate orig = g_api.OCIEnvNlsCreate;
    if (!orig) return OCI_ERROR;
    sword rc = orig(envpp, mode, ctxp, malocfp, ralocfp, mfreefp, xtramemsz, usrmempp, charset, ncharset);
    if ((rc == OCI_SUCCESS || rc == OCI_SUCCESS_WITH_INFO) && envpp && g_recording.load()) {
        OCIEnv* env = nullptr;
        if (ocit_safe_read(envpp, &env, sizeof(env))) state_record_env(env, charset, ncharset);
    }
    return rc;
}

static std::string decode_client_text(const void* text, ub4 len, ub2 charset) {
    if (!text || len == 0) return std::string();
    if (len > 4096) len = 4096;
    std::vector<unsigned char> buf(len);
    if (!ocit_safe_read(text, &buf[0], len)) return std::string();
    size_t n = len;
    while (n > 0 && buf[n - 1] == 0) --n;
    return utf8_from_oracle(&buf[0], n, charset);
}

// OCIAttrGet is called through the original pointer, never a hook; keep the
// faulting call isolated in a POD-only helper so /EHa can unwind safely.
static bool seh_ocia_attr_get(dvoid* handle, ub4 htype, dvoid* valuep, ub4* sizep, ub4 attr, OCIError* errhp) {
    if (!handle || !valuep || !g_api.OCIAttrGet) return false;
    __try {
        return g_api.OCIAttrGet(handle, htype, valuep, sizep, attr, errhp) == OCI_SUCCESS;
    } __except (EXCEPTION_EXECUTE_HANDLER) {
        return false;
    }
}

static std::string attr_text_string(dvoid* handle, ub4 htype, ub4 attr, OCIError* errhp, ub2 charset) {
    // Oracle text attributes follow the OraText** convention: OCI writes an
    // internal string pointer and its byte length; the caller must copy it out.
    const OraText* ptr = nullptr;
    ub4 sz = 0;
    if (!seh_ocia_attr_get(handle, htype, (dvoid*)&ptr, &sz, attr, errhp) || !ptr || sz == 0) return std::string();
    OraText buf[512];
    size_t n = sz > sizeof(buf) ? sizeof(buf) : (size_t)sz;
    if (!ocit_safe_read(ptr, buf, n)) return std::string();
    while (n > 0 && buf[n - 1] == 0) --n;
    if (n == 0) return std::string();
    return utf8_from_oracle(buf, n, charset);
}

// Existing sessions may have been logged in before the DLL was injected.
// Probe each missing identity field once via the original OCIAttrGet and cache
// the answer in the service table. Errors/empty values are ignored safely.
static void lazy_acquire_svc_identity(OCISvcCtx* svcctx, OCIError* errhp) {
    if (!svcctx || !g_api.OCIAttrGet) return;
    // A null error handle is tolerated: attribute probing is skipped (safe degrade).
    if (!errhp) return;
    bool probeLogin = false, probeDatabase = false;
    if (!state_claim_svc_identity_probe(svcctx, &probeLogin, &probeDatabase)) return;
    std::string login, database;
    ub2 charset = state_env(state_svc(svcctx).env).charset;
    if (probeLogin) {
        void* session = nullptr;
        ub4 sz = (ub4)sizeof(void*);
        // Real 32-bit oci.dll reads/writes sizep for these pointer attributes;
        // a null sizep commonly fails or leaves the pointer untouched.
        if (seh_ocia_attr_get(svcctx, OCI_HTYPE_SVCCTX, &session, &sz, OCI_ATTR_SESSION, errhp) && session) {
            login = attr_text_string(session, OCI_HTYPE_SESSION, OCI_ATTR_USERNAME, errhp, charset);
            if (login.empty()) {
                login = attr_text_string(session, OCI_HTYPE_SESSION, OCI_ATTR_CURRENT_SCHEMA, errhp, charset);
            }
        }
    }
    if (probeDatabase) {
        OCIServer* server = nullptr;
        ub4 sz = (ub4)sizeof(void*);
        if (seh_ocia_attr_get(svcctx, OCI_HTYPE_SVCCTX, &server, &sz, OCI_ATTR_SERVER, errhp) && server) {
            // Many clients leave OCI_ATTR_DBNAME empty on the OCIServer; fall
            // back to the external/internal name attributes as real oci.h does.
            static const ub4 serverAttrs[] = {OCI_ATTR_DBNAME, OCI_ATTR_EXTERNAL_NAME, OCI_ATTR_INTERNAL_NAME};
            for (ub4 attr : serverAttrs) {
                database = attr_text_string(server, OCI_HTYPE_SERVER, attr, errhp, charset);
                if (!database.empty()) break;
            }
            if (database.empty()) database = state_server(server);
        }
    }
    if (!login.empty() || !database.empty()) state_record_login(svcctx, login, database);
}

sword __cdecl Hook_OCILogon(OCIEnv* env, OCIError* errhp, OCISvcCtx** svcpp,
    const OraText* username, ub4 uname_len, const OraText* password, ub4 passwd_len,
    const OraText* dbname, ub4 dbname_len) {
    Guard g;
    fn_OCILogon orig = g_api.OCILogon;
    if (!orig) return OCI_ERROR;
    sword rc = orig(env, errhp, svcpp, username, uname_len, password, passwd_len, dbname, dbname_len);
    if ((rc == OCI_SUCCESS || rc == OCI_SUCCESS_WITH_INFO) && g_recording.load()) {
        OCISvcCtx* svc = nullptr;
        if (svcpp && ocit_safe_read(svcpp, &svc, sizeof(svc)) && svc) {
            ub2 cs = state_env(env).charset;
            std::string user = decode_client_text(username, uname_len, cs);
            std::string db = decode_client_text(dbname, dbname_len, cs);
            state_record_svc(svc, env, user, db);
        }
    }
    return rc;
}

sword __cdecl Hook_OCILogon2(OCIEnv* env, OCIError* errhp, OCISvcCtx** svcpp,
    const OraText* username, ub4 uname_len, const OraText* password, ub4 passwd_len,
    const OraText* dbname, ub4 dbname_len, ub4 mode) {
    Guard g;
    fn_OCILogon2 orig = g_api.OCILogon2;
    if (!orig) return OCI_ERROR;
    sword rc = orig(env, errhp, svcpp, username, uname_len, password, passwd_len, dbname, dbname_len, mode);
    if ((rc == OCI_SUCCESS || rc == OCI_SUCCESS_WITH_INFO) && g_recording.load()) {
        OCISvcCtx* svc = nullptr;
        if (svcpp && ocit_safe_read(svcpp, &svc, sizeof(svc)) && svc) {
            ub2 cs = state_env(env).charset;
            state_record_svc(svc, env, decode_client_text(username, uname_len, cs), decode_client_text(dbname, dbname_len, cs));
        }
    }
    return rc;
}

sword __cdecl Hook_OCIServerAttach(OCIServer* server, OCIError* errhp, const OraText* dblink, sb4 dblink_len, ub4 mode) {
    Guard g;
    fn_OCIServerAttach orig = g_api.OCIServerAttach;
    if (!orig) return OCI_ERROR;
    sword rc = orig(server, errhp, dblink, dblink_len, mode);
    if ((rc == OCI_SUCCESS || rc == OCI_SUCCESS_WITH_INFO) && g_recording.load() && dblink_len > 0) {
        std::string db = decode_client_text(dblink, (ub4)dblink_len, 0);
        state_record_server(server, db);
    }
    return rc;
}

sword __cdecl Hook_OCISessionBegin(OCISvcCtx* svcctx, OCIError* errhp, OCISession* session, ub4 credt, ub4 mode) {
    Guard g;
    fn_OCISessionBegin orig = g_api.OCISessionBegin;
    if (!orig) return OCI_ERROR;
    sword rc = orig(svcctx, errhp, session, credt, mode);
    if ((rc == OCI_SUCCESS || rc == OCI_SUCCESS_WITH_INFO) && g_recording.load() && svcctx && g_api.OCIAttrGet) {
        std::string user;
        if (session) {
            user = attr_text_string(session, OCI_HTYPE_SESSION, OCI_ATTR_USERNAME, errhp, 0);
        }
        OCIServer* server = nullptr;
        ub4 sz = sizeof(server);
        std::string db;
        if (g_api.OCIAttrGet(svcctx, OCI_HTYPE_SVCCTX, &server, &sz, OCI_ATTR_SERVER, errhp) == OCI_SUCCESS && server) {
            db = state_server(server);
        }
        if (!user.empty() || !db.empty()) {
            state_record_login(svcctx, user, db);
        }
    }
    return rc;
}

static void record_prepare(void* stmt, const OraText* sql, ub4 sql_len, void* svc, sword rc) {
    if ((rc != OCI_SUCCESS && rc != OCI_SUCCESS_WITH_INFO) || !stmt || !sql) return;
    size_t n = sql_len;
    if (n > 128u * 1024u) n = 128u * 1024u;
    std::vector<unsigned char> buf(n);
    if (n > 0 && ocit_safe_read(sql, &buf[0], n)) state_prepare(stmt, &buf[0], n, svc);
}

sword __cdecl Hook_OCIStmtPrepare(OCIStmt* stmt, OCIError* errhp, const OraText* sql, ub4 sql_len, ub4 language, ub4 mode) {
    Guard g;
    fn_OCIStmtPrepare orig = g_api.OCIStmtPrepare;
    if (!orig) return OCI_ERROR;
    sword rc = orig(stmt, errhp, sql, sql_len, language, mode);
    if (g_recording.load()) record_prepare(stmt, sql, sql_len, nullptr, rc);
    return rc;
}

sword __cdecl Hook_OCIStmtPrepare2(OCISvcCtx* svcctx, OCIStmt** stmtpp, OCIError* errhp,
    const OraText* sql, ub4 sql_len, const OraText* tag, ub4 taglen, ub4 language, ub4 mode) {
    Guard g;
    fn_OCIStmtPrepare2 orig = g_api.OCIStmtPrepare2;
    if (!orig) return OCI_ERROR;
    sword rc = orig(svcctx, stmtpp, errhp, sql, sql_len, tag, taglen, language, mode);
    if (g_recording.load() && (rc == OCI_SUCCESS || rc == OCI_SUCCESS_WITH_INFO) && stmtpp) {
        OCIStmt* stmt = nullptr;
        if (ocit_safe_read(stmtpp, &stmt, sizeof(stmt))) record_prepare(stmt, sql, sql_len, svcctx, rc);
    }
    return rc;
}

sword __cdecl Hook_OCIBindByName(OCIStmt* stmt, OCIBind** bindpp, OCIError* errhp,
    const OraText* placeholder, sb4 placeh_len, dvoid* valuep, sb4 value_sz, ub2 dty,
    dvoid* indp, ub2* alenp, ub2* rcodep, ub4 maxarr_len, ub4* curelep, ub4 mode) {
    Guard g;
    fn_OCIBindByName orig = g_api.OCIBindByName;
    if (!orig) return OCI_ERROR;
    sword rc = orig(stmt, bindpp, errhp, placeholder, placeh_len, valuep, value_sz, dty, indp, alenp, rcodep, maxarr_len, curelep, mode);
    if ((rc == OCI_SUCCESS || rc == OCI_SUCCESS_WITH_INFO) && g_recording.load()) {
        record_bind_prepared(stmt, placeholder, placeh_len, dty, valuep, (sb8)value_sz, indp, alenp, false, rcodep, mode, 0);
    }
    return rc;
}

sword __cdecl Hook_OCIBindByName2(OCIStmt* stmt, OCIBind** bindpp, OCIError* errhp,
    const OraText* placeholder, sb4 placeh_len, dvoid* valuep, sb8 value_sz, ub2 dty,
    dvoid* indp, ub4* alenp, ub2* rcodep, ub4 maxarr_len, ub4* curelep, ub4 mode) {
    Guard g;
    fn_OCIBindByName2 orig = g_api.OCIBindByName2;
    if (!orig) return OCI_ERROR;
    sword rc = orig(stmt, bindpp, errhp, placeholder, placeh_len, valuep, value_sz, dty, indp, alenp, rcodep, maxarr_len, curelep, mode);
    if ((rc == OCI_SUCCESS || rc == OCI_SUCCESS_WITH_INFO) && g_recording.load()) {
        record_bind_prepared(stmt, placeholder, placeh_len, dty, valuep, value_sz, indp, alenp, true, rcodep, mode, 0);
    }
    return rc;
}

sword __cdecl Hook_OCIBindByPos(OCIStmt* stmt, OCIBind** bindpp, OCIError* errhp, ub4 pos,
    dvoid* valuep, sb4 value_sz, ub2 dty, dvoid* indp, ub2* alenp, ub2* rcodep,
    ub4 maxarr_len, ub4* curelep, ub4 mode) {
    Guard g;
    fn_OCIBindByPos orig = g_api.OCIBindByPos;
    if (!orig) return OCI_ERROR;
    sword rc = orig(stmt, bindpp, errhp, pos, valuep, value_sz, dty, indp, alenp, rcodep, maxarr_len, curelep, mode);
    if ((rc == OCI_SUCCESS || rc == OCI_SUCCESS_WITH_INFO) && g_recording.load()) {
        record_bind_prepared(stmt, nullptr, 0, dty, valuep, (sb8)value_sz, indp, alenp, false, rcodep, mode, pos);
    }
    return rc;
}

sword __cdecl Hook_OCIBindByPos2(OCIStmt* stmt, OCIBind** bindpp, OCIError* errhp, ub4 pos,
    dvoid* valuep, sb8 value_sz, ub2 dty, dvoid* indp, ub4* alenp, ub2* rcodep,
    ub4 maxarr_len, ub4* curelep, ub4 mode) {
    Guard g;
    fn_OCIBindByPos2 orig = g_api.OCIBindByPos2;
    if (!orig) return OCI_ERROR;
    sword rc = orig(stmt, bindpp, errhp, pos, valuep, value_sz, dty, indp, alenp, rcodep, maxarr_len, curelep, mode);
    if ((rc == OCI_SUCCESS || rc == OCI_SUCCESS_WITH_INFO) && g_recording.load()) {
        record_bind_prepared(stmt, nullptr, 0, dty, valuep, value_sz, indp, alenp, true, rcodep, mode, pos);
    }
    return rc;
}

sword __cdecl Hook_OCIStmtExecute(OCISvcCtx* svcctx, OCIStmt* stmt, OCIError* errhp,
    ub4 iters, ub4 rowoff, const OCISnapshot* snap, OCIDefine* defn, ub4 mode) {
    Guard g;
    fn_OCIStmtExecute orig = g_api.OCIStmtExecute;
    if (!orig) return OCI_ERROR;
    if (!g_recording.load()) return orig(svcctx, stmt, errhp, iters, rowoff, snap, defn, mode);

    if (g.entered) lazy_acquire_svc_identity(svcctx, errhp);
    flush_fetch(stmt);
    SvcInfo svc = state_svc(svcctx);
    ub2 charset = state_env(svc.env).charset;
    std::string sql;
    bool sqlTruncated = false;
    void* svcFromStmt = nullptr;
    state_sql(stmt, charset, &sql, &sqlTruncated, &svcFromStmt);
    bool bindsTruncated = false;
    std::vector<BindMeta> binds = state_binds(stmt, &bindsTruncated);
    std::vector<std::pair<std::string, std::string>> values;
    values.reserve(binds.size());
    for (const auto& b : binds) {
        values.emplace_back(bind_type_name(b.dty), decode_bind_value(b, charset));
    }
    int64_t startQpc = 0;
    QueryPerformanceCounter((LARGE_INTEGER*)&startQpc);
    sword rc = orig(svcctx, stmt, errhp, iters, rowoff, snap, defn, mode);
    uint64_t durUs = qpc_now_us(&startQpc);
    int32_t oraCode = 0;
    std::string oraMsg;
    if ((rc == OCI_ERROR || rc == OCI_SUCCESS_WITH_INFO) && errhp && g_api.OCIErrorGet) {
        OraText msgbuf[512] = {0};
        sb4 code = 0;
        if (g_api.OCIErrorGet(errhp, 1, nullptr, &code, msgbuf, sizeof(msgbuf), OCI_HTYPE_ERROR) == OCI_SUCCESS) {
            oraCode = (int32_t)code;
            size_t n = 0;
            while (n < sizeof(msgbuf) - 1 && msgbuf[n]) ++n;
            oraMsg = utf8_from_oracle(msgbuf, n, 0);
        }
    }
    int64_t rowCount = 0;
    if (g_api.OCIAttrGet && stmt) {
        ub4 rows = 0; ub4 sz = sizeof(rows);
        if (g_api.OCIAttrGet(stmt, OCI_HTYPE_STMT, &rows, &sz, OCI_ATTR_ROW_COUNT, errhp) == OCI_SUCCESS) rowCount = (int64_t)rows;
    }
    uint64_t seq = g_seq.fetch_add(1);
    state_set_stmt_svc(stmt, svcctx);
    state_record_exec(stmt, seq, rowCount);

    std::vector<uint8_t> body;
    put_u64(body, seq);
    put_u64(body, queue_dropped());
    put_u64(body, (uint64_t)(uintptr_t)stmt);
    put_u64(body, (uint64_t)(uintptr_t)svcctx);
    put_i64(body, (int64_t)hooks_unix_ns());
    put_u64(body, durUs);
    put_i64(body, rowCount);
    put_i32(body, oraCode);
    put_str(body, svc.login);
    put_str(body, svc.database);
    put_str(body, sql);
    put_str(body, oraMsg);
    size_t countPos = body.size();
    put_u32(body, 0);
    size_t emittedBinds = 0;
    for (size_t i = 0; i < binds.size(); ++i) {
        size_t need = 12 + binds[i].name.size() + values[i].first.size() + values[i].second.size();
        if (body.size() + need > (size_t)OCIT_MAX_BODY) {
            bindsTruncated = true;
            break;
        }
        put_str(body, binds[i].name);
        put_str(body, values[i].first);
        put_str(body, values[i].second);
        ++emittedBinds;
    }
    for (int j = 0; j < 4; ++j) {
        body[countPos + j] = (uint8_t)((emittedBinds >> (8 * j)) & 0xFF);
    }
    uint16_t flags = 0;
    if (sqlTruncated) flags |= OCIT_FLAG_TRUNCATED_SQL;
    if (bindsTruncated) flags |= OCIT_FLAG_TRUNCATED_BINDS;
    if (rc == OCI_ERROR || oraCode != 0) flags |= OCIT_FLAG_IS_ERROR;
    queue_push(make_frame(OCIT_SQL_EXEC, flags, body));
    return rc;
}

static sword do_fetch(void* stmt, sword rc, int64_t startQpc, bool forceSummary, OCIError* errhp) {
    if (!g_recording.load() || !stmt) return rc;
    uint64_t durUs = qpc_now_us(&startQpc);
    int64_t rows = 0;
    ub4 r = 0; ub4 sz = sizeof(r);
    if (seh_ocia_attr_get(stmt, OCI_HTYPE_STMT, &r, &sz, OCI_ATTR_ROW_COUNT, errhp)) rows = (int64_t)r;
    state_add_fetch(stmt, durUs, rows);
    if (rc == OCI_NO_DATA || rc < 0 || forceSummary) flush_fetch(stmt);
    return rc;
}

sword __cdecl Hook_OCIStmtFetch(OCIStmt* stmt, OCIError* errhp, ub4 nrows, ub2 orientation, ub4 mode) {
    Guard g;
    fn_OCIStmtFetch orig = g_api.OCIStmtFetch;
    if (!orig) return OCI_ERROR;
    if (!g_recording.load()) return orig(stmt, errhp, nrows, orientation, mode);
    int64_t q = 0; QueryPerformanceCounter((LARGE_INTEGER*)&q);
    sword rc = orig(stmt, errhp, nrows, orientation, mode);
    return do_fetch(stmt, rc, q, false, errhp);
}

sword __cdecl Hook_OCIStmtFetch2(OCIStmt* stmt, OCIError* errhp, ub4 nrows, ub2 orientation, sb4 scrollOffset, ub4 mode) {
    Guard g;
    fn_OCIStmtFetch2 orig = g_api.OCIStmtFetch2;
    if (!orig) return OCI_ERROR;
    if (!g_recording.load()) return orig(stmt, errhp, nrows, orientation, scrollOffset, mode);
    int64_t q = 0; QueryPerformanceCounter((LARGE_INTEGER*)&q);
    sword rc = orig(stmt, errhp, nrows, orientation, scrollOffset, mode);
    return do_fetch(stmt, rc, q, false, errhp);
}

static sword do_tx(OCISvcCtx* svcctx, sword rc, uint64_t durUs, uint8_t kind) {
    if (!g_recording.load()) return rc;
    SvcInfo svc = state_svc(svcctx);
    std::vector<uint8_t> body;
    put_u64(body, g_seq.fetch_add(1));
    put_u64(body, queue_dropped());
    put_u64(body, (uint64_t)(uintptr_t)svcctx);
    put_i64(body, (int64_t)hooks_unix_ns());
    put_u64(body, durUs);
    put_u8(body, kind);
    put_str(body, svc.login);
    put_str(body, svc.database);
    queue_push(make_frame(OCIT_TX_EVENT, 0, body));
    return rc;
}

sword __cdecl Hook_OCITransCommit(OCISvcCtx* svc, OCIError* errhp, ub4 flags) {
    Guard g;
    fn_OCITransCommit orig = g_api.OCITransCommit;
    if (!orig) return OCI_ERROR;
    if (!g_recording.load()) return orig(svc, errhp, flags);
    int64_t q = 0; QueryPerformanceCounter((LARGE_INTEGER*)&q);
    sword rc = orig(svc, errhp, flags);
    return do_tx(svc, rc, qpc_now_us(&q), OCIT_TX_COMMIT);
}

sword __cdecl Hook_OCITransRollback(OCISvcCtx* svc, OCIError* errhp, ub4 flags) {
    Guard g;
    fn_OCITransRollback orig = g_api.OCITransRollback;
    if (!orig) return OCI_ERROR;
    if (!g_recording.load()) return orig(svc, errhp, flags);
    int64_t q = 0; QueryPerformanceCounter((LARGE_INTEGER*)&q);
    sword rc = orig(svc, errhp, flags);
    return do_tx(svc, rc, qpc_now_us(&q), OCIT_TX_ROLLBACK);
}

sword __cdecl Hook_OCIStmtRelease(OCIStmt* stmt, OCIError* errhp, const OraText* tag, ub4 tag_len, ub4 mode) {
    Guard g;
    fn_OCIStmtRelease orig = g_api.OCIStmtRelease;
    if (!orig) return OCI_ERROR;
    if (g_recording.load()) {
        flush_fetch(stmt);
        state_erase_stmt(stmt);
    }
    return orig(stmt, errhp, tag, tag_len, mode);
}

sword __cdecl Hook_OCIHandleFree(dvoid* handle, ub4 type) {
    Guard g;
    fn_OCIHandleFree orig = g_api.OCIHandleFree;
    if (!orig) return OCI_ERROR;
    if (g_recording.load()) {
        if (type == OCI_HTYPE_STMT) { flush_fetch(handle); state_erase_stmt(handle); }
        else if (type == OCI_HTYPE_SVCCTX) state_erase_svc(handle);
        else if (type == OCI_HTYPE_ENV) state_erase_env(handle);
        else if (type == OCI_HTYPE_SERVER) state_erase_server(handle);
    }
    return orig(handle, type);
}

template <typename Fn>
void add_hook(HMODULE mod, const char* name, LPVOID detour, Fn* original) {
    FARPROC p = GetProcAddress(mod, name);
    if (!p) return;
    if (MH_CreateHook((LPVOID)p, detour, (LPVOID*)original) == MH_OK) {
        MH_EnableHook((LPVOID)p);
    }
}

} // namespace

uint32_t hooks_arch_id() {
#if defined(_WIN64)
    return 0;
#else
    return 1;
#endif
}

uint64_t hooks_unix_ns() {
    FILETIME ft;
    GetSystemTimeAsFileTime(&ft);
    uint64_t t = ((uint64_t)ft.dwHighDateTime << 32) | ft.dwLowDateTime;
    return (t - 116444736000000000ull) * 100ull;
}

uint64_t hooks_qpc_us(int64_t* state) { return qpc_now_us(state); }

void hooks_set_recording(bool on) {
    g_recording.store(on);
    if (!on) state_clear_all();
}

bool hooks_recording() { return g_recording.load(); }

bool hooks_install_once() {
    std::lock_guard<std::mutex> lock(g_initMu);
    if (g_initialized) return true;
    HMODULE mod = GetModuleHandleW(L"oci.dll");
    if (!mod) return false;
    if (MH_Initialize() != MH_OK) return false;

    // Optional functions: GetProcAddress + attr/error helpers first.
    g_api.OCIErrorGet = (fn_OCIErrorGet)GetProcAddress(mod, "OCIErrorGet");
    g_api.OCIAttrGet = (fn_OCIAttrGet)GetProcAddress(mod, "OCIAttrGet");

    add_hook(mod, "OCIEnvCreate", (LPVOID)Hook_OCIEnvCreate, &g_api.OCIEnvCreate);
    add_hook(mod, "OCIEnvNlsCreate", (LPVOID)Hook_OCIEnvNlsCreate, &g_api.OCIEnvNlsCreate);
    add_hook(mod, "OCILogon", (LPVOID)Hook_OCILogon, &g_api.OCILogon);
    add_hook(mod, "OCILogon2", (LPVOID)Hook_OCILogon2, &g_api.OCILogon2);
    add_hook(mod, "OCIServerAttach", (LPVOID)Hook_OCIServerAttach, &g_api.OCIServerAttach);
    add_hook(mod, "OCISessionBegin", (LPVOID)Hook_OCISessionBegin, &g_api.OCISessionBegin);
    add_hook(mod, "OCIStmtPrepare", (LPVOID)Hook_OCIStmtPrepare, &g_api.OCIStmtPrepare);
    add_hook(mod, "OCIStmtPrepare2", (LPVOID)Hook_OCIStmtPrepare2, &g_api.OCIStmtPrepare2);
    add_hook(mod, "OCIBindByName", (LPVOID)Hook_OCIBindByName, &g_api.OCIBindByName);
    add_hook(mod, "OCIBindByName2", (LPVOID)Hook_OCIBindByName2, &g_api.OCIBindByName2);
    add_hook(mod, "OCIBindByPos", (LPVOID)Hook_OCIBindByPos, &g_api.OCIBindByPos);
    add_hook(mod, "OCIBindByPos2", (LPVOID)Hook_OCIBindByPos2, &g_api.OCIBindByPos2);
    add_hook(mod, "OCIStmtExecute", (LPVOID)Hook_OCIStmtExecute, &g_api.OCIStmtExecute);
    add_hook(mod, "OCIStmtFetch", (LPVOID)Hook_OCIStmtFetch, &g_api.OCIStmtFetch);
    add_hook(mod, "OCIStmtFetch2", (LPVOID)Hook_OCIStmtFetch2, &g_api.OCIStmtFetch2);
    add_hook(mod, "OCITransCommit", (LPVOID)Hook_OCITransCommit, &g_api.OCITransCommit);
    add_hook(mod, "OCITransRollback", (LPVOID)Hook_OCITransRollback, &g_api.OCITransRollback);
    add_hook(mod, "OCIHandleFree", (LPVOID)Hook_OCIHandleFree, &g_api.OCIHandleFree);
    add_hook(mod, "OCIStmtRelease", (LPVOID)Hook_OCIStmtRelease, &g_api.OCIStmtRelease);

    g_initialized = true;
    return true;
}
