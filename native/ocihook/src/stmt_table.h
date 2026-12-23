#pragma once
#include <stdint.h>
#include <string>
#include <vector>
#include "bind_decoder.h"

struct EnvInfo {
    ub2 charset = 0;
    ub2 ncharset = 0;
};

struct SvcInfo {
    void* env = nullptr;
    std::string login;
    std::string database;
    bool loginProbed = false;
    bool databaseProbed = false;
};

struct FetchSnapshot {
    bool pending = false;
    uint64_t execSeq = 0;
    uint64_t fetchUs = 0;
    int64_t rowCount = 0;
};

void state_record_env(void* env, ub2 charset, ub2 ncharset);
EnvInfo state_env(void* env);
void state_record_svc(void* svc, void* env, const std::string& login, const std::string& database);
SvcInfo state_svc(void* svc);
void state_record_server(void* server, const std::string& dblink);
std::string state_server(void* server);
void state_record_login(void* svc, const std::string& login, const std::string& database);
// Claims the one-time identity probe for an existing/pre-hook service context.
// Outputs whether username/service still need to be queried via OCIAttrGet.
bool state_claim_svc_identity_probe(void* svc, bool* probeLogin, bool* probeDatabase);

void state_prepare(void* stmt, const void* sql, size_t len, void* svc);
ub2 state_stmt_charset(void* stmt);
void state_bind(void* stmt, const BindMeta& bind);
std::vector<BindMeta> state_binds(void* stmt, bool* truncated);
bool state_sql(void* stmt, ub2 charset, std::string* out, bool* truncated, void** svcOut);
void state_record_exec(void* stmt, uint64_t seq, int64_t rowCount);
void state_set_stmt_svc(void* stmt, void* svc);
void state_add_fetch(void* stmt, uint64_t fetchUs, int64_t rowCount);
FetchSnapshot state_take_fetch(void* stmt);
bool state_stmt_last_exec(void* stmt, uint64_t* seq);
void state_erase_stmt(void* stmt);
void state_erase_svc(void* svc);
void state_erase_env(void* env);
void state_erase_server(void* server);
void state_clear_all();
void state_begin_session(void);
