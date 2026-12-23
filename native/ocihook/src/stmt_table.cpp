#include "stmt_table.h"
#include "nls_codec.h"
#include "protocol.h"
#include <unordered_map>
#include <mutex>

namespace {
struct StmtState {
    std::string sqlRaw;
    void* svc = nullptr;
    std::vector<BindMeta> binds;
    bool bindOverflow = false;
    uint64_t lastExecSeq = 0;
    bool fetchPending = false;
    uint64_t fetchUs = 0;
    int64_t rowCount = 0;
};

std::mutex g_mu;
std::unordered_map<void*, EnvInfo> g_envs;
std::unordered_map<void*, SvcInfo> g_svcs;
std::unordered_map<void*, std::string> g_servers;
std::unordered_map<void*, StmtState> g_stmts;
}

void state_record_env(void* env, ub2 charset, ub2 ncharset) {
    if (!env) return;
    std::lock_guard<std::mutex> lock(g_mu);
    g_envs[env] = EnvInfo{charset, ncharset};
}

EnvInfo state_env(void* env) {
    std::lock_guard<std::mutex> lock(g_mu);
    auto it = g_envs.find(env);
    if (it == g_envs.end()) return EnvInfo{};
    return it->second;
}

void state_record_svc(void* svc, void* env, const std::string& login, const std::string& database) {
    if (!svc) return;
    std::lock_guard<std::mutex> lock(g_mu);
    SvcInfo& info = g_svcs[svc];
    if (env) info.env = env;
    if (!login.empty()) info.login = login;
    if (!database.empty()) info.database = database;
}

SvcInfo state_svc(void* svc) {
    std::lock_guard<std::mutex> lock(g_mu);
    auto it = g_svcs.find(svc);
    if (it == g_svcs.end()) return SvcInfo{};
    return it->second;
}

void state_record_server(void* server, const std::string& dblink) {
    if (!server) return;
    std::lock_guard<std::mutex> lock(g_mu);
    g_servers[server] = dblink;
}

std::string state_server(void* server) {
    std::lock_guard<std::mutex> lock(g_mu);
    auto it = g_servers.find(server);
    if (it == g_servers.end()) return std::string();
    return it->second;
}

void state_record_login(void* svc, const std::string& login, const std::string& database) {
    if (!svc) return;
    std::lock_guard<std::mutex> lock(g_mu);
    SvcInfo& info = g_svcs[svc];
    if (!login.empty()) info.login = login;
    if (!database.empty()) info.database = database;
}

bool state_claim_svc_identity_probe(void* svc, bool* probeLogin, bool* probeDatabase) {
    if (probeLogin) *probeLogin = false;
    if (probeDatabase) *probeDatabase = false;
    if (!svc) return false;
    std::lock_guard<std::mutex> lock(g_mu);
    SvcInfo& info = g_svcs[svc];
    bool needLogin = info.login.empty() && !info.loginProbed;
    bool needDatabase = info.database.empty() && !info.databaseProbed;
    if (needLogin) info.loginProbed = true;
    if (needDatabase) info.databaseProbed = true;
    if (probeLogin) *probeLogin = needLogin;
    if (probeDatabase) *probeDatabase = needDatabase;
    return needLogin || needDatabase;
}

void state_prepare(void* stmt, const void* sql, size_t len, void* svc) {
    if (!stmt) return;
    std::lock_guard<std::mutex> lock(g_mu);
    StmtState& st = g_stmts[stmt];
    st.sqlRaw.assign((const char*)sql, len);
    st.svc = svc;
    st.binds.clear();
    st.bindOverflow = false;
    st.lastExecSeq = 0;
    st.fetchPending = false;
    st.fetchUs = 0;
    st.rowCount = 0;
}

ub2 state_stmt_charset(void* stmt) {
    if (!stmt) return 0;
    std::lock_guard<std::mutex> lock(g_mu);
    auto it = g_stmts.find(stmt);
    if (it == g_stmts.end() || !it->second.svc) return 0;
    auto sit = g_svcs.find(it->second.svc);
    if (sit == g_svcs.end() || !sit->second.env) return 0;
    auto eit = g_envs.find(sit->second.env);
    if (eit == g_envs.end()) return 0;
    return eit->second.charset;
}

void state_bind(void* stmt, const BindMeta& bind) {
    if (!stmt) return;
    std::lock_guard<std::mutex> lock(g_mu);
    StmtState& st = g_stmts[stmt];
    for (auto& old : st.binds) {
        if (!old.name.empty() && old.name == bind.name) {
            old = bind;
            return;
        }
    }
    if (st.binds.size() >= 256) {
        st.bindOverflow = true;
        return;
    }
    st.binds.push_back(bind);
}

std::vector<BindMeta> state_binds(void* stmt, bool* truncated) {
    if (truncated) *truncated = false;
    std::lock_guard<std::mutex> lock(g_mu);
    auto it = g_stmts.find(stmt);
    if (it == g_stmts.end()) return {};
    std::vector<BindMeta> out = it->second.binds;
    if (out.size() > OCIT_MAX_BINDS) {
        out.resize(OCIT_MAX_BINDS);
        if (truncated) *truncated = true;
    }
    if (it->second.bindOverflow && truncated) *truncated = true;
    return out;
}

bool state_sql(void* stmt, ub2 charset, std::string* out, bool* truncated, void** svcOut) {
    if (truncated) *truncated = false;
    std::string raw;
    {
        std::lock_guard<std::mutex> lock(g_mu);
        auto it = g_stmts.find(stmt);
        if (it == g_stmts.end()) return false;
        raw = it->second.sqlRaw;
        if (svcOut) *svcOut = it->second.svc;
    }
    size_t n = raw.size();
    while (n > 0 && raw[n - 1] == 0) --n;
    std::string sql = utf8_from_oracle(raw.data(), n, charset);
    truncate_utf8(sql, OCIT_SQL_LIMIT, truncated);
    if (out) *out = std::move(sql);
    return true;
}

void state_record_exec(void* stmt, uint64_t seq, int64_t rowCount) {
    std::lock_guard<std::mutex> lock(g_mu);
    auto it = g_stmts.find(stmt);
    if (it == g_stmts.end()) return;
    it->second.lastExecSeq = seq;
    it->second.fetchPending = false;
    it->second.fetchUs = 0;
    it->second.rowCount = rowCount;
}

void state_set_stmt_svc(void* stmt, void* svc) {
    std::lock_guard<std::mutex> lock(g_mu);
    auto it = g_stmts.find(stmt);
    if (it != g_stmts.end() && svc) it->second.svc = svc;
}

void state_add_fetch(void* stmt, uint64_t fetchUs, int64_t rowCount) {
    std::lock_guard<std::mutex> lock(g_mu);
    auto it = g_stmts.find(stmt);
    if (it == g_stmts.end()) return;
    StmtState& st = it->second;
    if (st.lastExecSeq == 0) return;
    st.fetchPending = true;
    st.fetchUs += fetchUs;
    st.rowCount = rowCount;
}

FetchSnapshot state_take_fetch(void* stmt) {
    FetchSnapshot out;
    std::lock_guard<std::mutex> lock(g_mu);
    auto it = g_stmts.find(stmt);
    if (it == g_stmts.end()) return out;
    StmtState& st = it->second;
    if (!st.fetchPending || st.lastExecSeq == 0) return out;
    out.pending = true;
    out.execSeq = st.lastExecSeq;
    out.fetchUs = st.fetchUs;
    out.rowCount = st.rowCount;
    st.fetchPending = false;
    st.fetchUs = 0;
    return out;
}

bool state_stmt_last_exec(void* stmt, uint64_t* seq) {
    std::lock_guard<std::mutex> lock(g_mu);
    auto it = g_stmts.find(stmt);
    if (it == g_stmts.end()) return false;
    if (seq) *seq = it->second.lastExecSeq;
    return it->second.lastExecSeq != 0;
}

void state_erase_stmt(void* stmt) {
    std::lock_guard<std::mutex> lock(g_mu);
    g_stmts.erase(stmt);
}

void state_erase_svc(void* svc) {
    std::lock_guard<std::mutex> lock(g_mu);
    g_svcs.erase(svc);
    for (auto it = g_stmts.begin(); it != g_stmts.end();) {
        if (it->second.svc == svc) it = g_stmts.erase(it);
        else ++it;
    }
}

void state_erase_env(void* env) {
    std::lock_guard<std::mutex> lock(g_mu);
    g_envs.erase(env);
    std::vector<void*> removedSvcs;
    for (auto it = g_svcs.begin(); it != g_svcs.end();) {
        if (it->second.env == env) {
            removedSvcs.push_back(it->first);
            it = g_svcs.erase(it);
        } else {
            ++it;
        }
    }
    for (auto it = g_stmts.begin(); it != g_stmts.end();) {
        bool drop = false;
        if (it->second.svc == nullptr) {
            drop = true; // an env owns statements even before their first execute
        } else {
            for (void* svc : removedSvcs) {
                if (it->second.svc == svc) { drop = true; break; }
            }
        }
        if (drop) it = g_stmts.erase(it);
        else ++it;
    }
}

void state_erase_server(void* server) {
    std::lock_guard<std::mutex> lock(g_mu);
    g_servers.erase(server);
}

void state_clear_all() {
    std::lock_guard<std::mutex> lock(g_mu);
    g_envs.clear();
    g_svcs.clear();
    g_servers.clear();
    g_stmts.clear();
}

void state_begin_session() {
    state_clear_all();
}
