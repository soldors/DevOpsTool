// mock_oci.cpp - a fake oci.dll exporting the scalar OCI entry points used by
// OpsTool's hook tests. It does not talk to any database. Build as oci.dll.
#include <windows.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <string>
#include <unordered_map>
#include <vector>
#include <mutex>
#include <algorithm>
#include <cwchar>
#include "../include/oci_minimal.h"

namespace {
struct EnvMock { int unused; };
struct SvcMock { EnvMock* env; void* server; std::string login, db; };
struct BindMock { std::string name; void* valuep; sb8 value_sz; ub2 dty; void* indp; const void* alenp; bool alen32; ub2* rcodep; ub4 pos; };
struct StmtMock {
    std::string sql;
    std::vector<BindMock> binds;
    ub4 rowCount = 0;
    int fetchRemaining = 0;
    ub4 totalFetch = 0;
};
std::mutex g_mu;
std::unordered_map<void*, StmtMock*> g_stmts;
std::unordered_map<void*, SvcMock*> g_svcs;
std::unordered_map<void*, std::string> g_servers;
thread_local struct { sb4 code = 0; char msg[512] = {0}; } t_lastError;

void set_error(sb4 code, const char* msg) {
    t_lastError.code = code;
    _snprintf_s(t_lastError.msg, sizeof(t_lastError.msg), _TRUNCATE, "%s", msg ? msg : "");
}

StmtMock* stmt_of(void* p) {
    std::lock_guard<std::mutex> lock(g_mu);
    auto it = g_stmts.find(p);
    return it == g_stmts.end() ? nullptr : it->second;
}

StmtMock* make_stmt(void* key) {
    StmtMock* s = new StmtMock();
    std::lock_guard<std::mutex> lock(g_mu);
    g_stmts[key] = s;
    return s;
}

std::string copy_sql(const OraText* sql, ub4 len) {
    if (!sql) return std::string();
    if (len == 0 || len == (ub4)-1) len = (ub4)strlen(sql);
    if (len > 131072) len = 131072;
    return std::string(sql, len);
}

bool starts_with_ci(const std::string& s, const char* p) {
    size_t n = strlen(p);
    if (s.size() < n) return false;
    for (size_t i = 0; i < n; ++i) {
        char a = s[i], b = p[i];
        if (a >= 'a' && a <= 'z') a = (char)(a - 'a' + 'A');
        if (b >= 'a' && b <= 'z') b = (char)(b - 'a' + 'A');
        if (a != b) return false;
    }
    return true;
}

bool mock_empty_username() {
    char v[8] = {0};
    DWORD n = GetEnvironmentVariableA("OPS_OCI_MOCK_EMPTY_USERNAME", v, (DWORD)sizeof(v));
    return n > 0 && v[0] != '0';
}
}

extern "C" {

__declspec(dllexport) sword __cdecl OCIEnvCreate(OCIEnv** envpp, ub4, dvoid*, dvoid* (*)(dvoid*, size_t),
    dvoid* (*)(dvoid*, dvoid*, size_t), void (*)(dvoid*, dvoid*), size_t, dvoid**) {
    if (!envpp) return OCI_ERROR;
    *envpp = (OCIEnv*)new EnvMock();
    return OCI_SUCCESS;
}

__declspec(dllexport) sword __cdecl OCIEnvNlsCreate(OCIEnv** envpp, ub4, dvoid*, dvoid* (*)(dvoid*, size_t),
    dvoid* (*)(dvoid*, dvoid*, size_t), void (*)(dvoid*, dvoid*), size_t, dvoid**, ub2, ub2) {
    return OCIEnvCreate(envpp, 0, nullptr, nullptr, nullptr, nullptr, 0, nullptr);
}

__declspec(dllexport) sword __cdecl OCILogon(OCIEnv* env, OCIError*, OCISvcCtx** svcpp,
    const OraText* user, ub4 ulen, const OraText* passwd, ub4 plen, const OraText* db, ub4 dlen) {
    if (passwd && plen == 3 && passwd[0] == 'b' && passwd[1] == 'a' && passwd[2] == 'd') {
        set_error(1017, "ORA-01017: invalid username/password; logon denied");
        return OCI_ERROR;
    }
    if (!svcpp) return OCI_ERROR;
    SvcMock* svc = new SvcMock();
    svc->env = (EnvMock*)env;
    svc->login = user ? std::string(user, ulen) : std::string();
    svc->db = db ? std::string(db, dlen) : std::string();
    *svcpp = (OCISvcCtx*)svc;
    std::lock_guard<std::mutex> lock(g_mu);
    g_svcs[svc] = svc;
    return OCI_SUCCESS;
}

__declspec(dllexport) sword __cdecl OCILogon2(OCIEnv* env, OCIError* err, OCISvcCtx** svcpp,
    const OraText* user, ub4 ulen, const OraText* passwd, ub4 plen, const OraText* db, ub4 dlen, ub4) {
    return OCILogon(env, err, svcpp, user, ulen, passwd, plen, db, dlen);
}

__declspec(dllexport) sword __cdecl OCIServerAttach(OCIServer* server, OCIError*, const OraText* dblink, sb4 len, ub4) {
    if (!server || !dblink) return OCI_ERROR;
    if (len < 0) len = (sb4)strlen(dblink);
    std::lock_guard<std::mutex> lock(g_mu);
    g_servers[server] = std::string(dblink, (size_t)len);
    return OCI_SUCCESS;
}

__declspec(dllexport) sword __cdecl OCISessionBegin(OCISvcCtx*, OCIError*, OCISession*, ub4, ub4) {
    // Keep this stub larger than a 5-byte jump so MinHook can place its trampoline.
    if (GetCurrentThreadId() == 0) return OCI_ERROR;
    return OCI_SUCCESS;
}

__declspec(dllexport) sword __cdecl OCIStmtPrepare(OCIStmt* stmt, OCIError*, const OraText* sql, ub4 len, ub4, ub4) {
    if (!stmt || !sql) return OCI_ERROR;
    StmtMock* s = stmt_of(stmt);
    if (!s) s = make_stmt(stmt);
    s->sql = copy_sql(sql, len);
    s->binds.clear();
    s->rowCount = 0;
    s->fetchRemaining = 0;
    s->totalFetch = 0;
    return OCI_SUCCESS;
}

__declspec(dllexport) sword __cdecl OCIStmtPrepare2(OCISvcCtx*, OCIStmt** stmtpp, OCIError*,
    const OraText* sql, ub4 len, const OraText*, ub4, ub4, ub4) {
    if (!stmtpp || !sql) return OCI_ERROR;
    StmtMock* s = make_stmt(nullptr);
    // Use the StmtMock address as the opaque OCIStmt handle the caller gets back.
    {
        std::lock_guard<std::mutex> lock(g_mu);
        g_stmts.erase(nullptr);
        g_stmts[s] = s;
    }
    *stmtpp = (OCIStmt*)s;
    s->sql = copy_sql(sql, len);
    return OCI_SUCCESS;
}

static sword bind_common(OCIStmt* stmt, const OraText* name, sb4 nlen, dvoid* valuep, sb8 value_sz, ub2 dty,
                         dvoid* indp, const void* alenp, bool alen32, ub2* rcodep, ub4 pos) {
    StmtMock* s = stmt_of(stmt);
    if (!s) return OCI_ERROR;
    BindMock b{};
    if (name && nlen > 0) b.name.assign(name, (size_t)nlen);
    else b.name = ":" + std::to_string(pos);
    b.valuep = valuep; b.value_sz = value_sz; b.dty = dty; b.indp = indp; b.alenp = alenp; b.alen32 = alen32;
    b.rcodep = rcodep; b.pos = pos;
    s->binds.push_back(b);
    return OCI_SUCCESS;
}

__declspec(dllexport) sword __cdecl OCIBindByName(OCIStmt* stmt, OCIBind**, OCIError*, const OraText* name, sb4 nlen,
    dvoid* valuep, sb4 value_sz, ub2 dty, dvoid* indp, ub2* alenp, ub2* rcodep, ub4, ub4*, ub4) {
    return bind_common(stmt, name, nlen, valuep, value_sz, dty, indp, alenp, false, rcodep, 0);
}
__declspec(dllexport) sword __cdecl OCIBindByName2(OCIStmt* stmt, OCIBind**, OCIError*, const OraText* name, sb4 nlen,
    dvoid* valuep, sb8 value_sz, ub2 dty, dvoid* indp, ub4* alenp, ub2* rcodep, ub4, ub4*, ub4) {
    return bind_common(stmt, name, nlen, valuep, value_sz, dty, indp, alenp, true, rcodep, 0);
}
__declspec(dllexport) sword __cdecl OCIBindByPos(OCIStmt* stmt, OCIBind**, OCIError*, ub4 pos,
    dvoid* valuep, sb4 value_sz, ub2 dty, dvoid* indp, ub2* alenp, ub2* rcodep, ub4, ub4*, ub4) {
    return bind_common(stmt, nullptr, 0, valuep, value_sz, dty, indp, alenp, false, rcodep, pos);
}
__declspec(dllexport) sword __cdecl OCIBindByPos2(OCIStmt* stmt, OCIBind**, OCIError*, ub4 pos,
    dvoid* valuep, sb8 value_sz, ub2 dty, dvoid* indp, ub4* alenp, ub2* rcodep, ub4, ub4*, ub4) {
    return bind_common(stmt, nullptr, 0, valuep, value_sz, dty, indp, alenp, true, rcodep, pos);
}

__declspec(dllexport) sword __cdecl OCIStmtExecute(OCISvcCtx*, OCIStmt* stmt, OCIError*,
    ub4 iters, ub4, const OCISnapshot*, OCIDefine*, ub4) {
    StmtMock* s = stmt_of(stmt);
    if (!s) return OCI_ERROR;
    std::string sql = s->sql;
    while (!sql.empty() && (sql[0] == ' ' || sql[0] == '\n' || sql[0] == '\t' || sql[0] == '\r')) sql.erase(sql.begin());
    if (starts_with_ci(sql, "ERR") || sql.find("FAIL_NOW") != std::string::npos) {
        set_error(942, "ORA-00942: table or view does not exist");
        return OCI_ERROR;
    }
    if (starts_with_ci(sql, "WARN")) {
        set_error(1406, "ORA-01406: fetched column value was truncated");
        s->rowCount = 0;
        return OCI_SUCCESS_WITH_INFO;
    }
    if (starts_with_ci(sql, "SELECT")) {
        s->rowCount = 0;
        s->totalFetch = 0;
        s->fetchRemaining = sql.find("EMPTY") != std::string::npos ? 0 : 12;
        return OCI_SUCCESS;
    }
    if (starts_with_ci(sql, "INSERT") || starts_with_ci(sql, "UPDATE") || starts_with_ci(sql, "DELETE") || starts_with_ci(sql, "MERGE")) {
        s->rowCount = (iters == 0 ? 1 : iters) * 7;
            return OCI_SUCCESS;
    }
    s->rowCount = iters == 0 ? 1 : iters;
    return OCI_SUCCESS;
}

static sword fetch_common(OCIStmt* stmt, ub4 nrows) {
    StmtMock* s = stmt_of(stmt);
    if (!s) return OCI_ERROR;
    if (s->fetchRemaining <= 0) {
        s->rowCount = s->totalFetch;
        return OCI_NO_DATA;
    }
    if (nrows == 0) nrows = 1;
    if ((int)nrows > s->fetchRemaining) nrows = (ub4)s->fetchRemaining;
    s->fetchRemaining -= (int)nrows;
    s->totalFetch += nrows;
    s->rowCount = s->totalFetch;
    return OCI_SUCCESS;
}

__declspec(dllexport) sword __cdecl OCIStmtFetch(OCIStmt* stmt, OCIError*, ub4 nrows, ub2, ub4) {
    return fetch_common(stmt, nrows);
}
__declspec(dllexport) sword __cdecl OCIStmtFetch2(OCIStmt* stmt, OCIError*, ub4 nrows, ub2, sb4, ub4) {
    return fetch_common(stmt, nrows);
}

__declspec(dllexport) sword __cdecl OCITransCommit(OCISvcCtx*, OCIError*, ub4) {
    if (GetCurrentProcessId() == 0) return OCI_ERROR;
    return OCI_SUCCESS;
}
__declspec(dllexport) sword __cdecl OCITransRollback(OCISvcCtx*, OCIError*, ub4) {
    if (GetCurrentProcessId() == 0 && GetCurrentThreadId() == 0) return OCI_ERROR;
    return OCI_SUCCESS;
}

__declspec(dllexport) sword __cdecl OCIStmtRelease(OCIStmt* stmt, OCIError*, const OraText*, ub4, ub4) {
    std::lock_guard<std::mutex> lock(g_mu);
    auto it = g_stmts.find(stmt);
    if (it != g_stmts.end()) {
        if (stmt == (OCIStmt*)it->second) delete it->second;
        g_stmts.erase(it);
    }
    return OCI_SUCCESS;
}

__declspec(dllexport) sword __cdecl OCIHandleFree(dvoid* handle, ub4 type) {
    if (type == OCI_HTYPE_STMT) {
        std::lock_guard<std::mutex> lock(g_mu);
        auto it = g_stmts.find(handle);
        if (it != g_stmts.end()) {
            if (handle == (void*)it->second) delete it->second;
            g_stmts.erase(it);
        }
    } else if (type == OCI_HTYPE_SVCCTX) {
        std::lock_guard<std::mutex> lock(g_mu);
        auto it = g_svcs.find(handle);
        if (it != g_svcs.end()) { delete it->second; g_svcs.erase(it); }
    } else if (type == OCI_HTYPE_ENV) {
        delete (EnvMock*)handle;
    }
    return OCI_SUCCESS;
}

__declspec(dllexport) sword __cdecl OCIErrorGet(dvoid*, ub4 recordno, OraText*, sb4* errcode,
    OraText* buf, ub4 bufsiz, ub4) {
    if (recordno != 1) return OCI_NO_DATA;
    if (errcode) *errcode = t_lastError.code;
    if (buf && bufsiz > 0) {
        _snprintf_s(buf, bufsiz, _TRUNCATE, "%s", t_lastError.msg);
    }
    return OCI_SUCCESS;
}

__declspec(dllexport) sword __cdecl OCIAttrGet(dvoid* handle, ub4 htype, dvoid* valuep, ub4* sizep, ub4 attr, OCIError* errhp) {
    if (!valuep) return OCI_ERROR;
    if (htype == OCI_HTYPE_STMT && attr == OCI_ATTR_ROW_COUNT) {
        if (!errhp) return OCI_INVALID_HANDLE;
        if (!sizep) return OCI_ERROR;
        StmtMock* s = stmt_of(handle);
        if (!s) return OCI_ERROR;
        *(ub4*)valuep = s->rowCount;
        *sizep = sizeof(ub4);
        return OCI_SUCCESS;
    }
    if (htype == OCI_HTYPE_SVCCTX && attr == OCI_ATTR_SERVER) {
        if (!sizep) return OCI_ERROR; // real OCI requires a non-null size pointer
        std::lock_guard<std::mutex> lock(g_mu);
        auto it = g_svcs.find(handle);
        if (it == g_svcs.end()) return OCI_ERROR;
        if (!it->second->server) it->second->server = it->second;
        *(void**)valuep = it->second->server;
        *sizep = sizeof(void*);
        return OCI_SUCCESS;
    }
    if (htype == OCI_HTYPE_SVCCTX && attr == OCI_ATTR_SESSION) {
        if (!sizep) return OCI_ERROR;
        std::lock_guard<std::mutex> lock(g_mu);
        auto it = g_svcs.find(handle);
        if (it == g_svcs.end()) return OCI_ERROR;
        *(void**)valuep = it->second;
        *sizep = sizeof(void*);
        return OCI_SUCCESS;
    }
    if (htype == OCI_HTYPE_SESSION && attr == OCI_ATTR_USERNAME) {
        if (!sizep) return OCI_ERROR;
        std::lock_guard<std::mutex> lock(g_mu);
        auto it = g_svcs.find(handle);
        if (it == g_svcs.end()) return OCI_ERROR;
        if (mock_empty_username()) {
            // Fallback path: username unavailable, CURRENT_SCHEMA must answer.
            *(const OraText**)valuep = "";
            *sizep = 0;
            return OCI_SUCCESS;
        }
        const std::string& s = it->second->login;
        // Real OCI text attributes use OraText**: store the internal pointer
        // and byte length, never copy into a caller stack buffer.
        *(const OraText**)valuep = s.data();
        *sizep = (ub4)s.size();
        return OCI_SUCCESS;
    }
    if (htype == OCI_HTYPE_SESSION && attr == OCI_ATTR_CURRENT_SCHEMA) {
        if (!sizep) return OCI_ERROR;
        std::lock_guard<std::mutex> lock(g_mu);
        auto it = g_svcs.find(handle);
        if (it == g_svcs.end()) return OCI_ERROR;
        static thread_local std::string schema;
        schema = it->second->login;
        for (char& c : schema) {
            if (c >= 'a' && c <= 'z') c = (char)(c - 'a' + 'A');
        }
        *(const OraText**)valuep = schema.data();
        *sizep = (ub4)schema.size();
        return OCI_SUCCESS;
    }
    if (htype == OCI_HTYPE_SERVER && attr == OCI_ATTR_DBNAME) {
        if (!sizep) return OCI_ERROR;
        // Most clients leave DBNAME empty on OCIServer; the hook must fall
        // back to EXTERNAL_NAME / INTERNAL_NAME.
        static const std::string empty;
        *(const OraText**)valuep = empty.data();
        *sizep = 0;
        return OCI_SUCCESS;
    }
    if (htype == OCI_HTYPE_SERVER && (attr == OCI_ATTR_EXTERNAL_NAME || attr == OCI_ATTR_INTERNAL_NAME)) {
        if (!sizep) return OCI_ERROR;
        std::lock_guard<std::mutex> lock(g_mu);
        auto it = g_svcs.find(handle);
        if (it == g_svcs.end()) return OCI_ERROR;
        const std::string& s = it->second->db;
        *(const OraText**)valuep = s.data();
        *sizep = (ub4)s.size();
        return OCI_SUCCESS;
    }
    return OCI_ERROR;
}

// Convenience for the mock client (not part of Oracle OCI).
__declspec(dllexport) void __cdecl OpsToolMockResetError() { t_lastError.code = 0; t_lastError.msg[0] = 0; }

} // extern "C"
