#pragma once
#include <stdint.h>
#include <stddef.h>

// Minimal Oracle OCI declarations. No Oracle SDK headers are required.
// Only the scalar OCI entry points and constants used by the hook are declared.

#ifdef __cplusplus
extern "C" {
#endif

typedef unsigned char ub1;
typedef unsigned short ub2;
typedef unsigned int ub4;
typedef signed char sb1;
typedef short sb2;
typedef int sb4;
typedef int64_t sb8;
typedef uint64_t ubig_ora;
typedef size_t eword;
typedef char OraText;
typedef int sword;
typedef void dvoid;

typedef struct OCIEnv OCIEnv;
typedef struct OCIError OCIError;
typedef struct OCISvcCtx OCISvcCtx;
typedef struct OCIStmt OCIStmt;
typedef struct OCIBind OCIBind;
typedef struct OCIDefine OCIDefine;
typedef struct OCIServer OCIServer;
typedef struct OCISession OCISession;
typedef struct OCISnapshot OCISnapshot;

#define OCI_SUCCESS 0
#define OCI_SUCCESS_WITH_INFO 1
#define OCI_NO_DATA 100
#define OCI_ERROR (-1)
#define OCI_INVALID_HANDLE (-2)

#define OCI_HTYPE_ENV 1
#define OCI_HTYPE_ERROR 2
#define OCI_HTYPE_SVCCTX 3
#define OCI_HTYPE_STMT 4
#define OCI_HTYPE_BIND 5
#define OCI_HTYPE_DEFINE 6
#define OCI_HTYPE_SERVER 8
#define OCI_HTYPE_SESSION 9

#define OCI_ATTR_SERVER 6
#define OCI_ATTR_SESSION 7
#define OCI_ATTR_ROW_COUNT 9
#define OCI_ATTR_USERNAME 22
#define OCI_ATTR_STMT_TYPE 24
#define OCI_ATTR_INTERNAL_NAME 25   // OCI_HTYPE_SERVER
#define OCI_ATTR_EXTERNAL_NAME 26   // OCI_HTYPE_SERVER
#define OCI_ATTR_DBNAME 41
#define OCI_ATTR_CURRENT_SCHEMA 224 // OCI_HTYPE_SESSION

#define OCI_STMT_SELECT 1
#define OCI_STMT_UPDATE 2
#define OCI_STMT_DELETE 3
#define OCI_STMT_INSERT 4
#define OCI_STMT_CREATE 5
#define OCI_STMT_DROP 6
#define OCI_STMT_ALTER 7
#define OCI_STMT_BEGIN 8
#define OCI_STMT_DECLARE 9

#define SQLT_CHR 1
#define SQLT_NUM 2
#define SQLT_INT 3
#define SQLT_FLT 4
#define SQLT_STR 5
#define SQLT_VNU 6
#define SQLT_LNG 8
#define SQLT_VCS 9
#define SQLT_DAT 12
#define SQLT_BFLOAT 21
#define SQLT_BDOUBLE 22
#define SQLT_UIN 68
#define SQLT_AFC 96
#define SQLT_CLOB 112
#define SQLT_BLOB 113
#define SQLT_BFILEE 114
#define SQLT_CFILEE 115
#define SQLT_RSET 116
#define SQLT_ODT 156

#define OCI_CHARSET_UTF16 1000
#define OCI_CHARSET_AL32UTF8 873
#define OCI_CHARSET_UTF8 871
#define OCI_CHARSET_ZHS16GBK 852
#define OCI_CHARSET_AL16UTF16 2000

typedef sword (*fn_OCIEnvCreate)(OCIEnv **, ub4, dvoid *, dvoid *(*)(dvoid *, size_t), dvoid *(*)(dvoid *, dvoid *, size_t), void (*)(dvoid *, dvoid *), size_t, dvoid **);
typedef sword (*fn_OCIEnvNlsCreate)(OCIEnv **, ub4, dvoid *, dvoid *(*)(dvoid *, size_t), dvoid *(*)(dvoid *, dvoid *, size_t), void (*)(dvoid *, dvoid *), size_t, dvoid **, ub2, ub2);
typedef sword (*fn_OCILogon)(OCIEnv *, OCIError *, OCISvcCtx **, const OraText *, ub4, const OraText *, ub4, const OraText *, ub4);
typedef sword (*fn_OCILogon2)(OCIEnv *, OCIError *, OCISvcCtx **, const OraText *, ub4, const OraText *, ub4, const OraText *, ub4, ub4);
typedef sword (*fn_OCIServerAttach)(OCIServer *, OCIError *, const OraText *, sb4, ub4);
typedef sword (*fn_OCISessionBegin)(OCISvcCtx *, OCIError *, OCISession *, ub4, ub4);
typedef sword (*fn_OCIStmtPrepare)(OCIStmt *, OCIError *, const OraText *, ub4, ub4, ub4);
typedef sword (*fn_OCIStmtPrepare2)(OCISvcCtx *, OCIStmt **, OCIError *, const OraText *, ub4, const OraText *, ub4, ub4, ub4);
typedef sword (*fn_OCIBindByName)(OCIStmt *, OCIBind **, OCIError *, const OraText *, sb4, dvoid *, sb4, ub2, dvoid *, ub2 *, ub2 *, ub4, ub4 *, ub4);
typedef sword (*fn_OCIBindByName2)(OCIStmt *, OCIBind **, OCIError *, const OraText *, sb4, dvoid *, sb8, ub2, dvoid *, ub4 *, ub2 *, ub4, ub4 *, ub4);
typedef sword (*fn_OCIBindByPos)(OCIStmt *, OCIBind **, OCIError *, ub4, dvoid *, sb4, ub2, dvoid *, ub2 *, ub2 *, ub4, ub4 *, ub4);
typedef sword (*fn_OCIBindByPos2)(OCIStmt *, OCIBind **, OCIError *, ub4, dvoid *, sb8, ub2, dvoid *, ub4 *, ub2 *, ub4, ub4 *, ub4);
typedef sword (*fn_OCIStmtExecute)(OCISvcCtx *, OCIStmt *, OCIError *, ub4, ub4, const OCISnapshot *, OCIDefine *, ub4);
typedef sword (*fn_OCIStmtFetch)(OCIStmt *, OCIError *, ub4, ub2, ub4);
typedef sword (*fn_OCIStmtFetch2)(OCIStmt *, OCIError *, ub4, ub2, sb4, ub4);
typedef sword (*fn_OCITransCommit)(OCISvcCtx *, OCIError *, ub4);
typedef sword (*fn_OCITransRollback)(OCISvcCtx *, OCIError *, ub4);
typedef sword (*fn_OCIHandleFree)(dvoid *, ub4);
typedef sword (*fn_OCIStmtRelease)(OCIStmt *, OCIError *, const OraText *, ub4, ub4);
typedef sword (*fn_OCIErrorGet)(dvoid *, ub4, OraText *, sb4 *, OraText *, ub4, ub4);
typedef sword (*fn_OCIAttrGet)(dvoid *, ub4, dvoid *, ub4 *, ub4, OCIError *);

#ifdef __cplusplus
}
#endif
