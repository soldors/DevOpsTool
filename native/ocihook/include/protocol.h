#pragma once
#include <stdint.h>
#include <stddef.h>

// OpsTool OCI Hook wire protocol. All integers are little-endian.
// This header is mirrored by internal/adapters/tracer/ocihook/protocol.go.

#ifdef __cplusplus
extern "C" {
#endif

#define OCIT_MAGIC 0x4F434954u
#define OCIT_VERSION 1u
#define OCIT_MAX_BODY (256u * 1024u)
#define OCIT_SQL_LIMIT (32u * 1024u)
#define OCIT_VALUE_LIMIT (4u * 1024u)
#define OCIT_MAX_BINDS 128u

enum OcitFrameType {
    OCIT_HELLO = 1,
    OCIT_SQL_EXEC = 2,
    OCIT_FETCH_DONE = 3,
    OCIT_TX_EVENT = 4,
    OCIT_HEARTBEAT = 5,
    OCIT_CMD_START = 16,
    OCIT_CMD_STOP = 17,
    OCIT_CMD_PING = 18
};

enum OcitFlags {
    OCIT_FLAG_TRUNCATED_SQL = 1u << 0,
    OCIT_FLAG_TRUNCATED_BINDS = 1u << 1,
    OCIT_FLAG_IS_ERROR = 1u << 2
};

enum OcitTxKind {
    OCIT_TX_COMMIT = 1,
    OCIT_TX_ROLLBACK = 2
};

#pragma pack(push, 1)
typedef struct OcitHeader {
    uint32_t magic;
    uint8_t version;
    uint8_t frameType;
    uint16_t flags;
    uint32_t bodyLen;
} OcitHeader;

// Local\OpsTool.OCIBoot.<targetPID> page layout (4 KiB; only first 548 bytes used).
typedef struct OcitBoot {
    uint32_t magic;       // 'OCIB' = 0x4F434942
    uint32_t version;     // 1
    uint64_t generation;  // changes for every Start/reattach
    uint32_t protocol;    // OCIT_VERSION
    uint32_t flags;
    uint32_t pipeNameChars;
    wchar_t pipeName[256];
} OcitBoot;
#pragma pack(pop)

#define OCIT_BOOT_MAGIC 0x4F434942u
#define OCIT_BOOT_VERSION 1u

#ifdef __cplusplus
}
#endif
