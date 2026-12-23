// mock_client.cpp - loops realistic OCI calls against the sibling oci.dll
// (mock_oci.cpp by default). Used for real injection end-to-end tests.
#include <windows.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <stdint.h>
#include <string>
#include "../include/oci_minimal.h"

namespace {
HMODULE g_oci = nullptr;
fn_OCIEnvNlsCreate pEnvNls = nullptr;
fn_OCILogon pLogon = nullptr;
fn_OCIStmtPrepare pPrepare = nullptr;
fn_OCIStmtPrepare2 pPrepare2 = nullptr;
fn_OCIBindByName pBindByName = nullptr;
fn_OCIBindByName2 pBindByName2 = nullptr;
fn_OCIBindByPos pBindByPos = nullptr;
fn_OCIBindByPos2 pBindByPos2 = nullptr;
fn_OCIStmtExecute pExecute = nullptr;
fn_OCIStmtFetch pFetch = nullptr;
fn_OCIStmtFetch2 pFetch2 = nullptr;
fn_OCITransCommit pCommit = nullptr;
fn_OCITransRollback pRollback = nullptr;
fn_OCIStmtRelease pRelease = nullptr;
fn_OCIHandleFree pFree = nullptr;
fn_OCIErrorGet pErrorGet = nullptr;

volatile LONG g_stopFlag = 0;
LONG g_iterations = 0;
int g_preLoginWaitMs = 0;
int g_idleAfter = -1;
int g_idleMs = 0;
char g_readyFile[600] = {0};

template <typename T> bool load(T& fn, const char* name) {
    fn = (T)GetProcAddress(g_oci, name);
    return fn != nullptr;
}

void record_iteration() { InterlockedIncrement(&g_iterations); }

DWORD WINAPI worker(LPVOID arg) {
    int tid = (int)(intptr_t)arg;
    OCIEnv* env = nullptr;
    OCISvcCtx* svc = nullptr;
    OCIError* err = (OCIError*)0x1;
    pEnvNls(&env, 0, nullptr, nullptr, nullptr, nullptr, 0, nullptr, OCI_CHARSET_AL32UTF8, 0);
    pLogon(env, err, &svc, (const OraText*)"scott", 5, (const OraText*)"tiger", 5, (const OraText*)"ORCLPDB1", 8);
    if (!env || !svc) return 1;
    if (tid == 0 && g_readyFile[0]) {
        FILE* f = fopen(g_readyFile, "wb");
        if (f) { fputs("ready", f); fclose(f); }
    }
    if (g_preLoginWaitMs > 0) Sleep((DWORD)g_preLoginWaitMs);

    const char* baseSql = "SELECT empno, ename FROM emp WHERE empno = :empno AND ename = :ename AND :maybe IS NULL";
    OCIStmt* persistent = (OCIStmt*)(uintptr_t)(0x2000 + tid);
    int iteration = 0;
    while (!g_stopFlag) {
        if (iteration > 0 && iteration % 8 == 0) {
            // Periodically create a fresh service context so an already-running
            // client can be injected and still expose login/db metadata.
            OCISvcCtx* fresh = nullptr;
            if (pLogon(env, err, &fresh, (const OraText*)"scott", 5, (const OraText*)"tiger", 5,
                       (const OraText*)"ORCLPDB1", 8) == OCI_SUCCESS && fresh) svc = fresh;
        }
        int id = 7000 + tid * 100 + iteration;
        char ename[32];
        _snprintf_s(ename, sizeof(ename), _TRUNCATE, "user%d", id);
        sb4 idVal = id;
        sb2 indMaybe = -1;
        OCIStmt* stmt = nullptr;
        bool release = false;
        if (iteration & 1) {
            if (pPrepare2(svc, &stmt, err, (const OraText*)baseSql, (ub4)strlen(baseSql), nullptr, 0, 0, 0) != OCI_SUCCESS) break;
            release = true;
        } else {
            stmt = persistent;
            pPrepare(stmt, err, (const OraText*)baseSql, (ub4)strlen(baseSql), 0, 0);
        }
        OCIBind* bind = nullptr;
        ub2 indlen = 0;
        ub2 alen = 0;
        switch (iteration & 3) {
        case 0:
            pBindByName(stmt, &bind, err, (const OraText*)":empno", 6, &idVal, sizeof(idVal), SQLT_INT, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByName(stmt, &bind, err, (const OraText*)":ename", 6, ename, (sb4)strlen(ename), SQLT_CHR, nullptr, &alen, nullptr, 0, nullptr, 0);
            pBindByName(stmt, &bind, err, (const OraText*)":maybe", 6, nullptr, 0, SQLT_CHR, &indMaybe, nullptr, nullptr, 0, nullptr, 0);
            break;
        case 1: {
            ub4 alen32 = (ub4)strlen(ename);
            pBindByName2(stmt, &bind, err, (const OraText*)":empno", 6, &idVal, (sb8)sizeof(idVal), SQLT_INT, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByName2(stmt, &bind, err, (const OraText*)":ename", 6, ename, (sb8)sizeof(ename), SQLT_CHR, nullptr, &alen32, nullptr, 0, nullptr, 0);
            pBindByName2(stmt, &bind, err, (const OraText*)":maybe", 6, nullptr, (sb8)0, SQLT_CHR, &indMaybe, nullptr, nullptr, 0, nullptr, 0);
            break;
        }
        case 2:
            pBindByPos(stmt, &bind, err, 1, &idVal, sizeof(idVal), SQLT_INT, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByPos(stmt, &bind, err, 2, ename, (sb4)strlen(ename), SQLT_CHR, nullptr, &alen, nullptr, 0, nullptr, 0);
            pBindByPos(stmt, &bind, err, 3, nullptr, 0, SQLT_CHR, &indMaybe, nullptr, nullptr, 0, nullptr, 0);
            break;
        default: {
            ub4 alen32 = (ub4)strlen(ename);
            pBindByPos2(stmt, &bind, err, 1, &idVal, (sb8)sizeof(idVal), SQLT_INT, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByPos2(stmt, &bind, err, 2, ename, (sb8)sizeof(ename), SQLT_CHR, nullptr, &alen32, nullptr, 0, nullptr, 0);
            pBindByPos2(stmt, &bind, err, 3, nullptr, (sb8)0, SQLT_CHR, &indMaybe, nullptr, nullptr, 0, nullptr, 0);
            break;
        }
        }
        (void)indlen;
        sword rc = pExecute(svc, stmt, err, 0, 0, nullptr, nullptr, 0);
        if (rc == OCI_SUCCESS) {
            for (int f = 0; f < 8; ++f) {
                if ((iteration & 1) == 0) rc = pFetch(stmt, err, 5, 0, 0);
                else rc = pFetch2(stmt, err, 5, 0, 0, 0);
                if (rc != OCI_SUCCESS) break;
            }
        }
        if (release) pRelease(stmt, err, nullptr, 0, 0);
        if (iteration % 3 == 0) pCommit(svc, err, 0);
        else if (iteration % 3 == 1) pRollback(svc, err, 0);

        // DML with numeric NUMBER bind and a cursor-like bind, using a stable pointer.
        OCIStmt* dml = (OCIStmt*)(uintptr_t)(0x3000 + tid);
        const char* upd = "UPDATE emp SET sal = :sal WHERE empno = :empno";
        pPrepare(dml, err, (const OraText*)upd, (ub4)strlen(upd), 0, 0);
        unsigned char numBytes[3] = {194, 2, 24}; // Oracle NUMBER 123
        pBindByName(dml, &bind, err, (const OraText*)":sal", 4, numBytes, sizeof(numBytes), SQLT_NUM, nullptr, &indlen, nullptr, 0, nullptr, 0);
        pBindByPos(dml, &bind, err, 2, &idVal, sizeof(idVal), SQLT_INT, nullptr, nullptr, nullptr, 0, nullptr, 0);
        pExecute(svc, dml, err, 1, 0, nullptr, nullptr, 0);

        // Error + OCIErrorGet path.
        OCIStmt* bad = (OCIStmt*)(uintptr_t)(0x4000 + tid);
        const char* errSql = "SELECT FAIL_NOW FROM dual";
        pPrepare(bad, err, (const OraText*)errSql, (ub4)strlen(errSql), 0, 0);
        if (pExecute(svc, bad, err, 0, 0, nullptr, nullptr, 0) != OCI_SUCCESS) {
            OraText msg[512] = {0}; sb4 code = 0;
            if (pErrorGet) pErrorGet(err, 1, nullptr, &code, msg, sizeof(msg), OCI_HTYPE_ERROR);
        }
        // Wild pointer: the hook must catch the access violation via SEH and never crash.
        OCIStmt* wild = (OCIStmt*)(uintptr_t)(0x5000 + tid);
        const char* wildSql = "SELECT :wild FROM dual";
        pPrepare(wild, err, (const OraText*)wildSql, (ub4)strlen(wildSql), 0, 0);
        pBindByName(wild, &bind, err, (const OraText*)":wild", 5, (void*)(uintptr_t)0x20, 32, SQLT_CHR, nullptr, nullptr, nullptr, 0, nullptr, 0);
        pExecute(svc, wild, err, 0, 0, nullptr, nullptr, 0);

        // Warning return code.
        OCIStmt* warn = (OCIStmt*)(uintptr_t)(0x6000 + tid);
        const char* warnSql = "WARN_SELECT 1 FROM dual";
        pPrepare(warn, err, (const OraText*)warnSql, (ub4)strlen(warnSql), 0, 0);
        pExecute(svc, warn, err, 0, 0, nullptr, nullptr, 0);

        // Explicit 12c+ BindBy*2 ABI probe: sb8 value_sz and ub4 alenp for both
        // named and positional binding (exercises the full stack frame on x86).
        {
            OCIStmt* b2 = (OCIStmt*)(uintptr_t)(0x9000 + tid);
            const char* b2Sql = "BIND2_PROBE";
            pPrepare(b2, err, (const OraText*)b2Sql, (ub4)strlen(b2Sql), 0, 0);
            int64_t bigVal = 1234567890123LL;
            char name2[32];
            _snprintf_s(name2, sizeof(name2), _TRUNCATE, "name2-value");
            ub4 name2Len = (ub4)strlen(name2);
            sb4 posVal = 4321;
            char pos2[32];
            _snprintf_s(pos2, sizeof(pos2), _TRUNCATE, "pos2-value");
            ub4 pos2Len = (ub4)strlen(pos2);
            pBindByName2(b2, &bind, err, (const OraText*)":n2", 3, &bigVal, (sb8)sizeof(bigVal), SQLT_INT, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByName2(b2, &bind, err, (const OraText*)":s2", 3, name2, (sb8)sizeof(name2), SQLT_CHR, nullptr, &name2Len, nullptr, 0, nullptr, 0);
            pBindByPos2(b2, &bind, err, 1, &posVal, (sb8)sizeof(posVal), SQLT_INT, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByPos2(b2, &bind, err, 2, pos2, (sb8)sizeof(pos2), SQLT_CHR, nullptr, &pos2Len, nullptr, 0, nullptr, 0);
            pExecute(svc, b2, err, 1, 0, nullptr, nullptr, 0);
        }

        if ((iteration & 3) == 0) {
            OCIStmt* probe = (OCIStmt*)(uintptr_t)(0x7000 + tid);
            const char* probeSql = "DECODE_PROBE";
            pPrepare(probe, err, (const OraText*)probeSql, (ub4)strlen(probeSql), 0, 0);
            unsigned char decBytes[4] = {194, 2, 24, 46}; // 123.45
            unsigned char negBytes[4] = {61, 100, 78, 102}; // -123 with 0x66 terminator
            unsigned char negNoTerm[3] = {61, 100, 78};     // -123 without terminator
            unsigned char dateBytes[7] = {120, 124, 1, 2, 4, 5, 6}; // 2024-01-02 03:04:05
            float bf = 1.5f;
            double bd = 2.25;
            unsigned int uin = 4000000000u;
            double dummy = 0;
            ub2 probeAlen = 0;
            pBindByName(probe, &bind, err, (const OraText*)":dec", 4, decBytes, sizeof(decBytes), SQLT_NUM, nullptr, &probeAlen, nullptr, 0, nullptr, 0);
            pBindByName(probe, &bind, err, (const OraText*)":neg", 4, negBytes, sizeof(negBytes), SQLT_NUM, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByName(probe, &bind, err, (const OraText*)":negNoTerm", 10, negNoTerm, sizeof(negNoTerm), SQLT_NUM, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByName(probe, &bind, err, (const OraText*)":date", 5, dateBytes, sizeof(dateBytes), SQLT_DAT, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByName(probe, &bind, err, (const OraText*)":bf", 3, &bf, sizeof(bf), SQLT_BFLOAT, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByName(probe, &bind, err, (const OraText*)":dbl", 4, &bd, sizeof(bd), SQLT_BDOUBLE, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByName(probe, &bind, err, (const OraText*)":uin", 4, &uin, sizeof(uin), SQLT_UIN, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByName(probe, &bind, err, (const OraText*)":lob", 4, &dummy, 8, SQLT_CLOB, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByName(probe, &bind, err, (const OraText*)":cur", 4, &dummy, 8, SQLT_RSET, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByName(probe, &bind, err, (const OraText*)":unk", 4, &dummy, 8, (ub2)999, nullptr, nullptr, nullptr, 0, nullptr, 0);
            const char* utf8 = "\xE4\xB8\xAD\xE6\x96\x87";
            pBindByName(probe, &bind, err, (const OraText*)":utf", 4, (void*)utf8, 6, SQLT_CHR, nullptr, nullptr, nullptr, 0, nullptr, 0);
            // OCINumber (SQLT_VNU): 1 length byte + NUMBER bytes in a 22-byte struct.
            // Keep every buffer alive until OCIStmtExecute below.
            auto fillVnu = [](unsigned char* out, const unsigned char* num, unsigned numLen) {
                memset(out, 0, 22);
                out[0] = (unsigned char)numLen;
                memcpy(out + 1, num, numLen);
            };
            const unsigned char vnuPosNum[] = {194, 2, 24, 46};              // 123.45
            const unsigned char vnuNegNum[] = {61, 100, 78, 56, 102};        // -123.45 (0x66)
            const unsigned char vnuSmallNum[] = {64, 51, 102};               // -0.005
            const unsigned char vnuHalfNum[] = {63, 96, 102};                // -0.05
            const unsigned char vnuZeroNum[] = {0x80};                       // 0
            const unsigned char vnuThousandNum[] = {61, 91, 101, 102};       // -1000
            const unsigned char vnuOneNum[] = {62, 100, 102};                // -1
            unsigned char vnuPos[22], vnuNeg[22], vnuSmall[22], vnuHalf[22], vnuZero[22], vnuThousand[22], vnuOne[22];
            fillVnu(vnuPos, vnuPosNum, sizeof(vnuPosNum));
            fillVnu(vnuNeg, vnuNegNum, sizeof(vnuNegNum));
            fillVnu(vnuSmall, vnuSmallNum, sizeof(vnuSmallNum));
            fillVnu(vnuHalf, vnuHalfNum, sizeof(vnuHalfNum));
            fillVnu(vnuZero, vnuZeroNum, sizeof(vnuZeroNum));
            fillVnu(vnuThousand, vnuThousandNum, sizeof(vnuThousandNum));
            fillVnu(vnuOne, vnuOneNum, sizeof(vnuOneNum));
            pBindByName(probe, &bind, err, (const OraText*)":vnuPos", 7, vnuPos, (sb4)sizeof(vnuPos), SQLT_VNU, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByName(probe, &bind, err, (const OraText*)":vnuNeg", 7, vnuNeg, (sb4)sizeof(vnuNeg), SQLT_VNU, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByName(probe, &bind, err, (const OraText*)":vnuSmall", 9, vnuSmall, (sb4)sizeof(vnuSmall), SQLT_VNU, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByName(probe, &bind, err, (const OraText*)":vnuHalf", 8, vnuHalf, (sb4)sizeof(vnuHalf), SQLT_VNU, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByName(probe, &bind, err, (const OraText*)":vnuZero", 8, vnuZero, (sb4)sizeof(vnuZero), SQLT_VNU, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByName(probe, &bind, err, (const OraText*)":vnuThousand", 12, vnuThousand, (sb4)sizeof(vnuThousand), SQLT_VNU, nullptr, nullptr, nullptr, 0, nullptr, 0);
            pBindByName(probe, &bind, err, (const OraText*)":vnuOne", 7, vnuOne, (sb4)sizeof(vnuOne), SQLT_VNU, nullptr, nullptr, nullptr, 0, nullptr, 0);
            // SQLT_STR with a NUL-terminated value inside a larger dirty buffer.
            char strDirty[64];
            memset(strDirty, 'X', sizeof(strDirty));
            memcpy(strDirty, "str-ok", 6);
            strDirty[6] = '\0';
            pBindByName(probe, &bind, err, (const OraText*)":str", 4, strDirty, (sb4)sizeof(strDirty), SQLT_STR,
                        nullptr, nullptr, nullptr, 0, nullptr, 0);
            // SQLT_VCS: native-endian ub2 length header followed by text.
            unsigned char vcsBuf[16];
            memset(vcsBuf, 0, sizeof(vcsBuf));
            ub2 vcsLen = 6;
            memcpy(vcsBuf, &vcsLen, sizeof(vcsLen));
            memcpy(vcsBuf + 2, "vcs-ok", 6);
            pBindByName(probe, &bind, err, (const OraText*)":vcs", 4, vcsBuf, (sb4)(2 + 6), SQLT_VCS,
                        nullptr, nullptr, nullptr, 0, nullptr, 0);
            // UTF-16LE placeholder name with placeh_len == -1 (double-NUL terminated).
            static const OraText utf16Name[] = {':', 0, 'p', 0, '_', 0, 'i', 0, 'd', 0, 0, 0};
            sb4 utf16Val = 77;
            pBindByName(probe, &bind, err, (const OraText*)utf16Name, -1, &utf16Val, (sb4)sizeof(utf16Val), SQLT_INT,
                        nullptr, nullptr, nullptr, 0, nullptr, 0);
            pExecute(svc, probe, err, 1, 0, nullptr, nullptr, 0);
        }

        if ((iteration & 31) == 0) {
            // 128 bind values of 4 KiB exceed the 256 KiB frame budget; the hook
            // must truncate the bind list with the truncatedBinds flag and must
            // never emit an oversized frame that disrupts the pipe.
            OCIStmt* big = (OCIStmt*)(uintptr_t)(0x8000 + tid);
            const char* bigSql = "BIG_PROBE";
            pPrepare(big, err, (const OraText*)bigSql, (ub4)strlen(bigSql), 0, 0);
            char bigBuf[4096];
            memset(bigBuf, 'A', sizeof(bigBuf));
            char name[24];
            for (int i = 0; i < 128; ++i) {
                _snprintf_s(name, sizeof(name), _TRUNCATE, ":b%d", i);
                pBindByName(big, &bind, err, (const OraText*)name, (sb4)strlen(name),
                            bigBuf, sizeof(bigBuf), SQLT_CHR, nullptr, nullptr, nullptr, 0, nullptr, 0);
            }
            pExecute(svc, big, err, 1, 0, nullptr, nullptr, 0);
        }

        record_iteration();
        ++iteration;
        if (g_idleAfter >= 0 && iteration == g_idleAfter && g_idleMs > 0) {
            Sleep((DWORD)g_idleMs);
        }
        Sleep(4);
    }
    pFree(env, OCI_HTYPE_ENV);
    return 0;
}

const char* arg_value(int argc, char** argv, const char* name, const char* def) {
    for (int i = 1; i + 1 < argc; ++i) if (strcmp(argv[i], name) == 0) return argv[i + 1];
    return def;
}
}

int main(int argc, char** argv) {
    SetErrorMode(SEM_FAILCRITICALERRORS | SEM_NOGPFAULTERRORBOX);
    wchar_t exe[MAX_PATH];
    GetModuleFileNameW(nullptr, exe, MAX_PATH);
    wchar_t* slash = wcsrchr(exe, L'\\');
    if (slash) slash[1] = 0;
    std::wstring dll(exe);
    dll += L"oci.dll";
    g_oci = LoadLibraryW(dll.c_str());
    if (!g_oci) return 2;
    pEnvNls = (fn_OCIEnvNlsCreate)GetProcAddress(g_oci, "OCIEnvNlsCreate");
    pLogon = (fn_OCILogon)GetProcAddress(g_oci, "OCILogon");
    pPrepare = (fn_OCIStmtPrepare)GetProcAddress(g_oci, "OCIStmtPrepare");
    pPrepare2 = (fn_OCIStmtPrepare2)GetProcAddress(g_oci, "OCIStmtPrepare2");
    pBindByName = (fn_OCIBindByName)GetProcAddress(g_oci, "OCIBindByName");
    pBindByName2 = (fn_OCIBindByName2)GetProcAddress(g_oci, "OCIBindByName2");
    pBindByPos = (fn_OCIBindByPos)GetProcAddress(g_oci, "OCIBindByPos");
    pBindByPos2 = (fn_OCIBindByPos2)GetProcAddress(g_oci, "OCIBindByPos2");
    pExecute = (fn_OCIStmtExecute)GetProcAddress(g_oci, "OCIStmtExecute");
    pFetch = (fn_OCIStmtFetch)GetProcAddress(g_oci, "OCIStmtFetch");
    pFetch2 = (fn_OCIStmtFetch2)GetProcAddress(g_oci, "OCIStmtFetch2");
    pCommit = (fn_OCITransCommit)GetProcAddress(g_oci, "OCITransCommit");
    pRollback = (fn_OCITransRollback)GetProcAddress(g_oci, "OCITransRollback");
    pRelease = (fn_OCIStmtRelease)GetProcAddress(g_oci, "OCIStmtRelease");
    pFree = (fn_OCIHandleFree)GetProcAddress(g_oci, "OCIHandleFree");
    pErrorGet = (fn_OCIErrorGet)GetProcAddress(g_oci, "OCIErrorGet");
    if (!pEnvNls || !pLogon || !pPrepare || !pPrepare2 || !pBindByName || !pBindByName2 ||
        !pBindByPos || !pBindByPos2 || !pExecute || !pFetch || !pFetch2 || !pCommit ||
        !pRollback || !pRelease || !pFree || !pErrorGet) return 3;

    int seconds = atoi(arg_value(argc, argv, "--seconds", "30"));
    int workers = atoi(arg_value(argc, argv, "--workers", "3"));
    if (workers < 1) workers = 1;
    if (workers > 8) workers = 8;
    g_preLoginWaitMs = atoi(arg_value(argc, argv, "--pre-login-wait-ms", "0"));
    g_idleAfter = atoi(arg_value(argc, argv, "--idle-after", "-1"));
    g_idleMs = atoi(arg_value(argc, argv, "--idle-ms", "0"));
    if (const char* rf = arg_value(argc, argv, "--ready-file", nullptr)) {
        _snprintf_s(g_readyFile, sizeof(g_readyFile), _TRUNCATE, "%s", rf);
    }
    HANDLE threads[8];
    for (int i = 0; i < workers; ++i) threads[i] = CreateThread(nullptr, 0, worker, (LPVOID)(intptr_t)i, 0, nullptr);
    DWORD start = GetTickCount();
    while ((GetTickCount() - start) < (DWORD)seconds * 1000) {
        Sleep(50);
        if (arg_value(argc, argv, "--stop-file", nullptr)) {
            // Optional early stop is not required by tests; they terminate the process.
        }
    }
    InterlockedExchange(&g_stopFlag, 1);
    for (int i = 0; i < workers; ++i) { WaitForSingleObject(threads[i], 3000); CloseHandle(threads[i]); }
    return 0;
}
