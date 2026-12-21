// Generated from internal/compiler/mir/ops/stdops.reg by TestStdOpHeaderFresh; do not edit.
#ifndef KIGUMI_RT_STD_OPS_H
#define KIGUMI_RT_STD_OPS_H
#ifndef KIGUMI_FREESTANDING
#include <string.h>
#endif
enum std_op {
    OP_LEN = 0,
    OP_STRING_TO_BYTES = 1,
    OP_STRING_FROM_BYTES = 2,
    OP_STRING_TRY_FROM_BYTES = 3,
    OP_EQUALS = 4,
    OP_COMPARE_TO = 5,
    OP_HASH = 6,
    OP_DISPLAY = 7,
    OP_STRING_BYTES = 8,
    OP_BYTES_SLICE = 9,
    OP_BYTES_ZEROS = 10,
    OP_BYTES_FILL = 11,
    OP_BYTES_FROM_ARRAY = 12,
    OP_BYTES_TRY_FROM_ARRAY = 13,
    OP_BYTES_CONCAT = 14,
    OP_BYTES_TRY_CONCAT = 15,
    OP_ARRAY_EMPTY = 16,
    OP_ARRAY_OF = 17,
    OP_ARRAY_PUSH = 18,
    OP_ARRAY_GROW_BY = 19,
    OP_ARRAY_LEN = 20,
    OP_ARRAY_GET = 21,
    OP_ARRAY_WITH = 22,
    OP_ARRAY_WITH_MUT = 23,
    OP_ARRAY_TAKE_AT = 24,
    OP_OPTION_TAKE = 25,
    OP_TEXT_PARSE_FLOAT = 26,
    OP_HOST_SHELL = 27,
    OP_HOST_ARGS = 28,
    OP_HOST_FILES = 29,
    OP_HOST_NET = 30,
    OP_HOST_DL = 31,
    OP_HOST_ENTROPY = 32,
    OP_HOST_SIGNALS = 33,
    OP_ARGS_GET = 34,
    OP_CSTRING_NEW = 35,
    OP_CSTRING_PTR = 36,
    OP_CSTRING_DROP = 37,
    OP_FFI_BYTES_FROM = 38,
    OP_FFI_BYTES_PTR = 39,
    OP_BYTES_GET = 40,
    OP_SUBTLE_CT_EQ = 41,
    OP_DL_SYMBOL_CALL = 42,
    OP_HOST_STDIN = 43,
    OP_HOST_STDOUT = 44,
    OP_PIN_NEW = 45,
    OP_PIN_PTR = 46,
    OP_PIN_WITH = 47,
    OP_PIN_DROP = 48,
    OP_PIN_RELEASE = 49,
    OP_PIN_RECLAIM = 50,
    OP_FFI_STRING = 51,
    OP_FFI_STRING_CHECKED = 52,
    OP_TASK_CURRENT_EXECUTOR = 53,
    OP_EXECUTOR_RUN_TO_COMPLETION = 54,
    OP_TASK_SPAWN = 55,
    OP_TASK_CANCEL = 56,
    OP_ARENA_CREATE = 57,
    OP_ALLOCATOR_SCOPE = 58,
    OP_ALLOCATOR_ALLOCATED = 59,
    OP_SHARED_NEW = 60,
    OP_SHARED_CLONE = 61,
    OP_SHARED_GET = 62,
    OP_SHARED_SET = 63,
    OP_SHARED_WITH = 64,
    OP_SHARED_WITH_MUT = 65,
    OP_SHARED_DOWNGRADE = 66,
    OP_WEAK_UPGRADE = 67,
    OP_NET_HTTP = 68,
    OP_NET_CONN_DROP = 69,
    OP_NET_LISTENER_DROP = 70,
    OP_BUILD_ONLY = 71,
    OP_ARGS_LEN = 72,
    OP_MATH_SQRT = 73,
    OP_MATH_FLOOR = 74,
    OP_MATH_CEIL = 75,
    OP_MATH_ROUND = 76,
    OP_MATH_POW = 77,
    OP_STRING_SLICE_BYTES = 78,
    OP_ARRAY_CLONE = 79,
    OP_WRAPPING_ADD = 80,
    OP_WRAPPING_SUB = 81,
    OP_WRAPPING_MUL = 82,
    OP_WRAPPING_SHL = 83,
    OP_WRAPPING_SHR = 84,
    OP_ROTATE_LEFT = 85,
    OP_ROTATE_RIGHT = 86,
    OP_CHAR_FROM_INT = 87,
    OP_FFI_STRING_LOSSY = 88,
    OP_UCELL_NEW = 89,
    OP_UCELL_GET = 90,
    OP_UCELL_SET = 91,
    OP_HOST_STDERR = 92,
    OP_BYTES_TRY_ZEROS = 93,
    OP_BYTES_TRY_FILL = 94,
    OP_SHARED_TRY_NEW = 95,
    OP_BLOCKING_POOL_NEW = 96,
    OP_BLOCKING_POOL_RUN = 97,
    OP_HANDLE_TABLE_NEW = 98,
    OP_HANDLE_TABLE_INSERT = 99,
    OP_HANDLE_TABLE_WITH = 100,
    OP_HANDLE_TABLE_REMOVE = 101,
    OP_HANDLE_TABLE_RECLAIM = 102,
    OP_HANDLE_TABLE_CLOSE = 103,
    OP_HANDLE_TABLE_DROP = 104,
    OP_HANDLE_RAW = 105,
    OP_HANDLE_DROP = 106,
    OP_WITH_ADDRESS = 107,
    OP_TASK_CANCEL_REQUESTED = 108,
    OP_SECURE_ERASE = 109,
    OP_SECURE_ERASE_RAW = 110,
    OP_SECURE_ERASE_TRY = 111,
    OP_TASK_THREAD_POOL_EXECUTOR = 112,
    OP_TASK_HANDOFF = 113,
    OP_ARRAY_FIRST = 114,
    OP_ARRAY_LAST = 115,
    OP_ARRAY_TRY_WITH_CAPACITY = 116,
    OP_ARRAY_TRY_COPY_RANGE = 117,
    OP_ARRAY_TRY_SLICE = 118,
    OP_ARRAY_TRY_REVERSE = 119,
    OP_ALLOC_WRAP = 120,
    OP_STRING_TRY_CONCAT = 121,
    OP_STRING_TRY_SLICE_BYTES = 122,
    OP_BYTES_TRY_SLICE = 123,
    OP_MAP_TRY_CLONE = 124,
    OP_MAP_TRY_ENTRIES = 125,
    OP_MAP_TRY_EMPTY = 126,
    OP_STRING_BUILDER_TRY_NEW = 127,
    OP_ARRAY_TRY_MAP = 128,
    OP_ARRAY_TRY_FILTER = 129,
    OP_ARRAY_TRY_CONCAT = 130,
    OP_ARRAY_TRY_APPEND_ALL = 131,
    OP_ARRAY_TRY_INSERT_AT = 132,
    OP_SHARED_TRY_GET = 133,
    OP_SHARED_TRY_DOWNGRADE = 134,
    OP_ARRAY_TRY_CLONE = 135,
    OP_BOX_NEW = 136,
    OP_BOX_TRY_NEW = 137,
    OP_BOX_GET = 138,
    OP_BOX_SET = 139,
    OP_BOX_WITH = 140,
    OP_BOX_WITH_MUT = 141,
    OP_BOX_INTO = 142,
    OP_STRING_TRY_TRIM = 143,
    OP_STRING_TRY_TO_UPPER = 144,
    OP_STRING_TRY_TO_LOWER = 145,
    OP_STRING_TRY_CHARS = 146,
    OP_STRING_TRY_SPLIT = 147,
    OP_TEXT_TRY_LINES = 148,
    OP_TEXT_TRY_GRAPHEMES = 149,
    OP_TEXT_TRY_REPLACE = 150,
    OP_TEXT_TRY_TRIM_PREFIX = 151,
    OP_TEXT_TRY_TRIM_SUFFIX = 152,
    OP_ARRAY_TRY_JOIN = 153,
    OP_ARRAY_TRY_SORTED_BY = 154,
    OP_STRING_BUILDER_TRY_PUSH = 155,
    OP_DEBUG_TRY = 156,
    OP_STRING_BUILDER_TRY_PUSH_BYTE = 157,
    OP_ARENA_TRY_CREATE = 158,
    OP_STRING_BUILDER_TRY_FREEZE = 159,
    OP_ARGS_GET_BYTES = 160,
    OP_OS_STRING_TRY_CLONE = 161,
    OP_TASK_YIELD_NOW = 162,
    OP_MAP_SEED = 163,
    OP_BYTES_INDEX_OF = 164,
    OP_STRING_CONTAINS = 165,
    OP_BYTES_LAST_INDEX_OF = 166,
    OP_UCELL_ATOMIC_LOAD = 167,
    OP_UCELL_ATOMIC_STORE = 168,
    OP_UCELL_ATOMIC_EXCHANGE = 169,
    OP_UCELL_ATOMIC_COMPARE_EXCHANGE = 170,
    OP_UCELL_ATOMIC_ADD = 171,
    OP_UCELL_ATOMIC_SUB = 172,
    OP_UCELL_ATOMIC_AND = 173,
    OP_UCELL_ATOMIC_OR = 174,
    OP_UCELL_ATOMIC_XOR = 175,
    OP_UNINIT_NEW = 176,
    OP_UNINIT_INITIALIZE = 177,
    OP_UNINIT_BORROW = 178,
    OP_UNINIT_BORROW_MUT = 179,
    OP_UNINIT_TAKE = 180,
    OP_UNINIT_DROP = 181,
    OP_UNINIT_COPY = 182,
    OP_BYTE_BUFFER_SET = 183,
    OP_BYTE_BUFFER_COPY_FROM = 184,
    OP_BYTE_BUFFER_FREEZE = 185,
    OP_BYTE_BUFFER_FREEZE_STRING = 186,
    OP_ARRAY_PUSH_COPY = 187,
    OP_SECRET_BARRIER_U64 = 188,
    OP_SECRET_MASK_NONZERO_U64 = 189,
    OP_SECRET_MASK_LT_U64 = 190,
    OP_SECRET_SELECT_U64 = 191,
    OP_SECRET_EQ_BYTES = 192,
    OP_SECRET_DECLASSIFY_BYTES = 193,
    OP_MATH_TO_BITS = 194,
    OP_MATH_FROM_BITS = 195,
    OP_BLOCK_TRY_NEW = 196,
    OP_BLOCK_LEN = 197,
    OP_BLOCK_GET = 198,
    OP_BLOCK_SET = 199,
    OP_ALLOCATOR_RESET = 200,
    OP_ALLOCATOR_CLOSE = 201,
    OP_SECRET_UNITS_OF = 202,
    OP_MUTEX_TRY_NEW = 203,
    OP_MUTEX_WITH_LOCK_IF_AVAILABLE = 204,
    OP_MUTEX_WITH_LOCK = 205,
    OP_TASK_WAIT_ANY = 206,
    OP_MUTEX_HELD_HERE = 207,
    OP_ARRAY_PUSH_BYTES = 208,
    OP_FIXED_GENERATE = 209,
    OP_FIXED_FROM_ARRAY = 210,
    OP_FIXED_FROM_ARRAY_MOVE = 211,
    OP_FIXED_TO_BYTES = 212,
    OP_BYTES_TO_FIXED = 213,
    OP_BYTE_BUFFER_GET_U64 = 214,
    OP_BYTE_BUFFER_SET_U64 = 215,
    OP_U64_MUL_HIGH = 216,
    OP_TASK_SLEEP_UNTIL = 217,
    OP_EXECUTOR_DRIVER = 218,
    OP_DRIVER_SPAWN = 219,
    OP_DRIVER_POLL = 220,
    OP_DRIVER_NEXT_DEADLINE = 221,
    OP_DRIVER_CLOSE = 222,
    OP_DRIVER_WAKER = 223,
    OP_WAKER_WAKE = 224,
    OP_MONOTONIC_NANOS = 225,
    OP_CHANNEL_OPEN = 226,
    OP_CHANNEL_RECEIVER = 227,
    OP_CHANNEL_STORE = 228,
    OP_CHANNEL_TRY_RECV = 229,
    OP_CHANNEL_SEND_WAIT = 230,
    OP_CHANNEL_RECV_WAIT = 231,
    OP_STRING_WITH_UTF8 = 232,
    OP_SHARED_REPLACE = 233,
    OP_MUTEX_REPLACE = 234,
    OP_PIN_WITH_MUT = 235,
    OP_ARRAY_TRY_SORT_BY = 236,
};
#define RT_STD_OPS_RETIRED_CASES case OP_BYTES_SLICE: case OP_BYTES_ZEROS: case OP_BYTES_FILL: case OP_BYTES_FROM_ARRAY: case OP_BYTES_CONCAT: case OP_SHARED_NEW: case OP_SHARED_GET: case OP_SHARED_DOWNGRADE: case OP_NET_HTTP: case OP_MATH_POW: case OP_STRING_SLICE_BYTES: case OP_ARRAY_CLONE: case OP_BYTES_TRY_FILL: case OP_SECURE_ERASE_TRY: case OP_ARRAY_TRY_COPY_RANGE: case OP_ARRAY_TRY_REVERSE: case OP_STRING_TRY_CONCAT: case OP_ARRAY_TRY_CONCAT: case OP_ARRAY_TRY_APPEND_ALL: case OP_ARRAY_TRY_CLONE: case OP_BOX_NEW: case OP_STRING_TRY_TRIM: case OP_STRING_TRY_TO_UPPER: case OP_STRING_TRY_TO_LOWER: case OP_STRING_TRY_SPLIT: case OP_TEXT_TRY_LINES: case OP_TEXT_TRY_GRAPHEMES: case OP_TEXT_TRY_REPLACE: case OP_TEXT_TRY_TRIM_PREFIX: case OP_TEXT_TRY_TRIM_SUFFIX: case OP_ARRAY_TRY_JOIN: case OP_STRING_BUILDER_TRY_PUSH: case OP_STRING_BUILDER_TRY_PUSH_BYTE: case OP_BYTES_INDEX_OF: case OP_STRING_CONTAINS: case OP_BYTES_LAST_INDEX_OF:
#ifndef KIGUMI_OP_SELECT
#define KIGUMI_OP_LEN
#define KIGUMI_OP_STRING_TO_BYTES
#define KIGUMI_OP_STRING_FROM_BYTES
#define KIGUMI_OP_STRING_TRY_FROM_BYTES
#define KIGUMI_OP_EQUALS
#define KIGUMI_OP_COMPARE_TO
#define KIGUMI_OP_HASH
#define KIGUMI_OP_DISPLAY
#define KIGUMI_OP_STRING_BYTES
#define KIGUMI_OP_BYTES_TRY_FROM_ARRAY
#define KIGUMI_OP_BYTES_TRY_CONCAT
#define KIGUMI_OP_ARRAY_EMPTY
#define KIGUMI_OP_ARRAY_OF
#define KIGUMI_OP_ARRAY_PUSH
#define KIGUMI_OP_ARRAY_GROW_BY
#define KIGUMI_OP_ARRAY_LEN
#define KIGUMI_OP_ARRAY_GET
#define KIGUMI_OP_ARRAY_WITH
#define KIGUMI_OP_ARRAY_WITH_MUT
#define KIGUMI_OP_ARRAY_TAKE_AT
#define KIGUMI_OP_OPTION_TAKE
#define KIGUMI_OP_TEXT_PARSE_FLOAT
#define KIGUMI_OP_HOST_SHELL
#define KIGUMI_OP_HOST_ARGS
#define KIGUMI_OP_HOST_FILES
#define KIGUMI_OP_HOST_NET
#define KIGUMI_OP_HOST_DL
#define KIGUMI_OP_HOST_ENTROPY
#define KIGUMI_OP_HOST_SIGNALS
#define KIGUMI_OP_ARGS_GET
#define KIGUMI_OP_CSTRING_NEW
#define KIGUMI_OP_CSTRING_PTR
#define KIGUMI_OP_CSTRING_DROP
#define KIGUMI_OP_FFI_BYTES_FROM
#define KIGUMI_OP_FFI_BYTES_PTR
#define KIGUMI_OP_BYTES_GET
#define KIGUMI_OP_SUBTLE_CT_EQ
#define KIGUMI_OP_DL_SYMBOL_CALL
#define KIGUMI_OP_HOST_STDIN
#define KIGUMI_OP_HOST_STDOUT
#define KIGUMI_OP_PIN_NEW
#define KIGUMI_OP_PIN_PTR
#define KIGUMI_OP_PIN_WITH
#define KIGUMI_OP_PIN_DROP
#define KIGUMI_OP_PIN_RELEASE
#define KIGUMI_OP_PIN_RECLAIM
#define KIGUMI_OP_FFI_STRING
#define KIGUMI_OP_FFI_STRING_CHECKED
#define KIGUMI_OP_TASK_CURRENT_EXECUTOR
#define KIGUMI_OP_EXECUTOR_RUN_TO_COMPLETION
#define KIGUMI_OP_TASK_SPAWN
#define KIGUMI_OP_TASK_CANCEL
#define KIGUMI_OP_ARENA_CREATE
#define KIGUMI_OP_ALLOCATOR_SCOPE
#define KIGUMI_OP_ALLOCATOR_ALLOCATED
#define KIGUMI_OP_SHARED_CLONE
#define KIGUMI_OP_SHARED_SET
#define KIGUMI_OP_SHARED_WITH
#define KIGUMI_OP_SHARED_WITH_MUT
#define KIGUMI_OP_WEAK_UPGRADE
#define KIGUMI_OP_NET_CONN_DROP
#define KIGUMI_OP_NET_LISTENER_DROP
#define KIGUMI_OP_BUILD_ONLY
#define KIGUMI_OP_ARGS_LEN
#define KIGUMI_OP_MATH_SQRT
#define KIGUMI_OP_MATH_FLOOR
#define KIGUMI_OP_MATH_CEIL
#define KIGUMI_OP_MATH_ROUND
#define KIGUMI_OP_WRAPPING_ADD
#define KIGUMI_OP_WRAPPING_SUB
#define KIGUMI_OP_WRAPPING_MUL
#define KIGUMI_OP_WRAPPING_SHL
#define KIGUMI_OP_WRAPPING_SHR
#define KIGUMI_OP_ROTATE_LEFT
#define KIGUMI_OP_ROTATE_RIGHT
#define KIGUMI_OP_CHAR_FROM_INT
#define KIGUMI_OP_FFI_STRING_LOSSY
#define KIGUMI_OP_UCELL_NEW
#define KIGUMI_OP_UCELL_GET
#define KIGUMI_OP_UCELL_SET
#define KIGUMI_OP_HOST_STDERR
#define KIGUMI_OP_BYTES_TRY_ZEROS
#define KIGUMI_OP_SHARED_TRY_NEW
#define KIGUMI_OP_BLOCKING_POOL_NEW
#define KIGUMI_OP_BLOCKING_POOL_RUN
#define KIGUMI_OP_HANDLE_TABLE_NEW
#define KIGUMI_OP_HANDLE_TABLE_INSERT
#define KIGUMI_OP_HANDLE_TABLE_WITH
#define KIGUMI_OP_HANDLE_TABLE_REMOVE
#define KIGUMI_OP_HANDLE_TABLE_RECLAIM
#define KIGUMI_OP_HANDLE_TABLE_CLOSE
#define KIGUMI_OP_HANDLE_TABLE_DROP
#define KIGUMI_OP_HANDLE_RAW
#define KIGUMI_OP_HANDLE_DROP
#define KIGUMI_OP_WITH_ADDRESS
#define KIGUMI_OP_TASK_CANCEL_REQUESTED
#define KIGUMI_OP_SECURE_ERASE
#define KIGUMI_OP_SECURE_ERASE_RAW
#define KIGUMI_OP_TASK_THREAD_POOL_EXECUTOR
#define KIGUMI_OP_TASK_HANDOFF
#define KIGUMI_OP_ARRAY_FIRST
#define KIGUMI_OP_ARRAY_LAST
#define KIGUMI_OP_ARRAY_TRY_WITH_CAPACITY
#define KIGUMI_OP_ARRAY_TRY_SLICE
#define KIGUMI_OP_ALLOC_WRAP
#define KIGUMI_OP_STRING_TRY_SLICE_BYTES
#define KIGUMI_OP_BYTES_TRY_SLICE
#define KIGUMI_OP_MAP_TRY_CLONE
#define KIGUMI_OP_MAP_TRY_ENTRIES
#define KIGUMI_OP_MAP_TRY_EMPTY
#define KIGUMI_OP_STRING_BUILDER_TRY_NEW
#define KIGUMI_OP_ARRAY_TRY_MAP
#define KIGUMI_OP_ARRAY_TRY_FILTER
#define KIGUMI_OP_ARRAY_TRY_INSERT_AT
#define KIGUMI_OP_SHARED_TRY_GET
#define KIGUMI_OP_SHARED_TRY_DOWNGRADE
#define KIGUMI_OP_BOX_TRY_NEW
#define KIGUMI_OP_BOX_GET
#define KIGUMI_OP_BOX_SET
#define KIGUMI_OP_BOX_WITH
#define KIGUMI_OP_BOX_WITH_MUT
#define KIGUMI_OP_BOX_INTO
#define KIGUMI_OP_STRING_TRY_CHARS
#define KIGUMI_OP_ARRAY_TRY_SORTED_BY
#define KIGUMI_OP_DEBUG_TRY
#define KIGUMI_OP_ARENA_TRY_CREATE
#define KIGUMI_OP_STRING_BUILDER_TRY_FREEZE
#define KIGUMI_OP_ARGS_GET_BYTES
#define KIGUMI_OP_OS_STRING_TRY_CLONE
#define KIGUMI_OP_TASK_YIELD_NOW
#define KIGUMI_OP_MAP_SEED
#define KIGUMI_OP_UCELL_ATOMIC_LOAD
#define KIGUMI_OP_UCELL_ATOMIC_STORE
#define KIGUMI_OP_UCELL_ATOMIC_EXCHANGE
#define KIGUMI_OP_UCELL_ATOMIC_COMPARE_EXCHANGE
#define KIGUMI_OP_UCELL_ATOMIC_ADD
#define KIGUMI_OP_UCELL_ATOMIC_SUB
#define KIGUMI_OP_UCELL_ATOMIC_AND
#define KIGUMI_OP_UCELL_ATOMIC_OR
#define KIGUMI_OP_UCELL_ATOMIC_XOR
#define KIGUMI_OP_UNINIT_NEW
#define KIGUMI_OP_UNINIT_INITIALIZE
#define KIGUMI_OP_UNINIT_BORROW
#define KIGUMI_OP_UNINIT_BORROW_MUT
#define KIGUMI_OP_UNINIT_TAKE
#define KIGUMI_OP_UNINIT_DROP
#define KIGUMI_OP_UNINIT_COPY
#define KIGUMI_OP_BYTE_BUFFER_SET
#define KIGUMI_OP_BYTE_BUFFER_COPY_FROM
#define KIGUMI_OP_BYTE_BUFFER_FREEZE
#define KIGUMI_OP_BYTE_BUFFER_FREEZE_STRING
#define KIGUMI_OP_ARRAY_PUSH_COPY
#define KIGUMI_OP_SECRET_BARRIER_U64
#define KIGUMI_OP_SECRET_MASK_NONZERO_U64
#define KIGUMI_OP_SECRET_MASK_LT_U64
#define KIGUMI_OP_SECRET_SELECT_U64
#define KIGUMI_OP_SECRET_EQ_BYTES
#define KIGUMI_OP_SECRET_DECLASSIFY_BYTES
#define KIGUMI_OP_MATH_TO_BITS
#define KIGUMI_OP_MATH_FROM_BITS
#define KIGUMI_OP_BLOCK_TRY_NEW
#define KIGUMI_OP_BLOCK_LEN
#define KIGUMI_OP_BLOCK_GET
#define KIGUMI_OP_BLOCK_SET
#define KIGUMI_OP_ALLOCATOR_RESET
#define KIGUMI_OP_ALLOCATOR_CLOSE
#define KIGUMI_OP_SECRET_UNITS_OF
#define KIGUMI_OP_MUTEX_TRY_NEW
#define KIGUMI_OP_MUTEX_WITH_LOCK_IF_AVAILABLE
#define KIGUMI_OP_MUTEX_WITH_LOCK
#define KIGUMI_OP_TASK_WAIT_ANY
#define KIGUMI_OP_MUTEX_HELD_HERE
#define KIGUMI_OP_ARRAY_PUSH_BYTES
#define KIGUMI_OP_FIXED_GENERATE
#define KIGUMI_OP_FIXED_FROM_ARRAY
#define KIGUMI_OP_FIXED_FROM_ARRAY_MOVE
#define KIGUMI_OP_FIXED_TO_BYTES
#define KIGUMI_OP_BYTES_TO_FIXED
#define KIGUMI_OP_BYTE_BUFFER_GET_U64
#define KIGUMI_OP_BYTE_BUFFER_SET_U64
#define KIGUMI_OP_U64_MUL_HIGH
#define KIGUMI_OP_TASK_SLEEP_UNTIL
#define KIGUMI_OP_EXECUTOR_DRIVER
#define KIGUMI_OP_DRIVER_SPAWN
#define KIGUMI_OP_DRIVER_POLL
#define KIGUMI_OP_DRIVER_NEXT_DEADLINE
#define KIGUMI_OP_DRIVER_CLOSE
#define KIGUMI_OP_DRIVER_WAKER
#define KIGUMI_OP_WAKER_WAKE
#define KIGUMI_OP_MONOTONIC_NANOS
#define KIGUMI_OP_CHANNEL_OPEN
#define KIGUMI_OP_CHANNEL_RECEIVER
#define KIGUMI_OP_CHANNEL_STORE
#define KIGUMI_OP_CHANNEL_TRY_RECV
#define KIGUMI_OP_CHANNEL_SEND_WAIT
#define KIGUMI_OP_CHANNEL_RECV_WAIT
#define KIGUMI_OP_STRING_WITH_UTF8
#define KIGUMI_OP_SHARED_REPLACE
#define KIGUMI_OP_MUTEX_REPLACE
#define KIGUMI_OP_PIN_WITH_MUT
#define KIGUMI_OP_ARRAY_TRY_SORT_BY
#define KIGUMI_STD_DYNAMIC
#endif
#ifdef KIGUMI_STD_DYNAMIC
static int rt_std_op_of(const char* key) {
    const char* k = key;
    if (!strncmp(k, "std/", 4)) k += 4;
    if (!strcmp(k, "prelude.Bytes.len") || !strcmp(k, "prelude.String.len") || !strcmp(k, "prelude.ByteBuffer.len")) return OP_LEN;
    if (!strcmp(k, "prelude.String.toBytes")) return OP_STRING_TO_BYTES;
    if (!strcmp(k, "prelude.String.fromBytes")) return OP_STRING_FROM_BYTES;
    if (!strcmp(k, "prelude.String.tryFromBytes")) return OP_STRING_TRY_FROM_BYTES;
    if (!strcmp(k, "prelude.debug") || !strcmp(k, "text.fromChar")) return OP_DISPLAY;
    if (!strcmp(k, "prelude.String.bytes")) return OP_STRING_BYTES;
    if (!strcmp(k, "prelude.Bytes.tryFromArray")) return OP_BYTES_TRY_FROM_ARRAY;
    if (!strcmp(k, "prelude.Bytes.tryConcat")) return OP_BYTES_TRY_CONCAT;
    if (!strcmp(k, "array.Array.empty")) return OP_ARRAY_EMPTY;
    if (!strcmp(k, "array.Array.of")) return OP_ARRAY_OF;
    if (!strcmp(k, "array.Array.push")) return OP_ARRAY_PUSH;
    if (!strcmp(k, "array.Array.growBy")) return OP_ARRAY_GROW_BY;
    if (!strcmp(k, "array.Array.len")) return OP_ARRAY_LEN;
    if (!strcmp(k, "array.Array.get")) return OP_ARRAY_GET;
    if (!strcmp(k, "array.Array.with")) return OP_ARRAY_WITH;
    if (!strcmp(k, "array.Array.withMut") || !strcmp(k, "prelude.FixedArray.withMut")) return OP_ARRAY_WITH_MUT;
    if (!strcmp(k, "array.Array.takeAt")) return OP_ARRAY_TAKE_AT;
    if (!strcmp(k, "prelude.Option.take")) return OP_OPTION_TAKE;
    if (!strcmp(k, "text.parseFloat")) return OP_TEXT_PARSE_FLOAT;
    if (!strcmp(k, "os.Host.shell")) return OP_HOST_SHELL;
    if (!strcmp(k, "os.Host.args")) return OP_HOST_ARGS;
    if (!strcmp(k, "os.Host.files")) return OP_HOST_FILES;
    if (!strcmp(k, "os.Host.net")) return OP_HOST_NET;
    if (!strcmp(k, "os.Host.dl")) return OP_HOST_DL;
    if (!strcmp(k, "os.Host.entropy")) return OP_HOST_ENTROPY;
    if (!strcmp(k, "os.Host.signals")) return OP_HOST_SIGNALS;
    if (!strcmp(k, "os.Args.get")) return OP_ARGS_GET;
    if (!strcmp(k, "ffi.CString.new")) return OP_CSTRING_NEW;
    if (!strcmp(k, "ffi.CString.ptr")) return OP_CSTRING_PTR;
    if (!strcmp(k, "ffi.CString.drop")) return OP_CSTRING_DROP;
    if (!strcmp(k, "ffi.bytesFrom")) return OP_FFI_BYTES_FROM;
    if (!strcmp(k, "ffi.bytesPtr") || !strcmp(k, "ffi.byteBufferPtr")) return OP_FFI_BYTES_PTR;
    if (!strcmp(k, "prelude.Bytes.get") || !strcmp(k, "prelude.ByteBuffer.get")) return OP_BYTES_GET;
    if (!strcmp(k, "crypto/subtle.constantTimeEq")) return OP_SUBTLE_CT_EQ;
    if (!strcmp(k, "ffi/dl.Symbol.call")) return OP_DL_SYMBOL_CALL;
    if (!strcmp(k, "os.Host.stdin")) return OP_HOST_STDIN;
    if (!strcmp(k, "os.Host.stdout")) return OP_HOST_STDOUT;
    if (!strcmp(k, "ffi.Pin.new")) return OP_PIN_NEW;
    if (!strcmp(k, "ffi.Pin.ptr")) return OP_PIN_PTR;
    if (!strcmp(k, "ffi.Pin.with")) return OP_PIN_WITH;
    if (!strcmp(k, "ffi.Pin.drop")) return OP_PIN_DROP;
    if (!strcmp(k, "ffi.Pin.release")) return OP_PIN_RELEASE;
    if (!strcmp(k, "ffi.Pin.reclaim")) return OP_PIN_RECLAIM;
    if (!strcmp(k, "ffi.string")) return OP_FFI_STRING;
    if (!strcmp(k, "ffi.stringChecked")) return OP_FFI_STRING_CHECKED;
    if (!strcmp(k, "task.currentThreadExecutor")) return OP_TASK_CURRENT_EXECUTOR;
    if (!strcmp(k, "task.Executor.runToCompletion")) return OP_EXECUTOR_RUN_TO_COMPLETION;
    if (!strcmp(k, "task.spawn")) return OP_TASK_SPAWN;
    if (!strcmp(k, "task.Task.cancel")) return OP_TASK_CANCEL;
    if (!strcmp(k, "alloc.Arena.create")) return OP_ARENA_CREATE;
    if (!strcmp(k, "alloc.AllocatorHandle.scope")) return OP_ALLOCATOR_SCOPE;
    if (!strcmp(k, "alloc.AllocatorHandle.allocated")) return OP_ALLOCATOR_ALLOCATED;
    if (!strcmp(k, "alloc.Shared.clone") || !strcmp(k, "alloc.Weak.clone")) return OP_SHARED_CLONE;
    if (!strcmp(k, "alloc.Shared.set")) return OP_SHARED_SET;
    if (!strcmp(k, "alloc.Shared.with") || !strcmp(k, "alloc.Local.with")) return OP_SHARED_WITH;
    if (!strcmp(k, "alloc.Shared.withMut") || !strcmp(k, "alloc.Local.withMut")) return OP_SHARED_WITH_MUT;
    if (!strcmp(k, "alloc.Weak.upgrade")) return OP_WEAK_UPGRADE;
    if (!strcmp(k, "net.Conn.drop")) return OP_NET_CONN_DROP;
    if (!strcmp(k, "net.Listener.drop")) return OP_NET_LISTENER_DROP;
    if (!strcmp(k, "os.Args.len")) return OP_ARGS_LEN;
    if (!strcmp(k, "math.sqrt")) return OP_MATH_SQRT;
    if (!strcmp(k, "math.floor")) return OP_MATH_FLOOR;
    if (!strcmp(k, "math.ceil")) return OP_MATH_CEIL;
    if (!strcmp(k, "math.round")) return OP_MATH_ROUND;
    if (!strcmp(k, "prelude.Char.fromInt")) return OP_CHAR_FROM_INT;
    if (!strcmp(k, "ffi.stringLossy")) return OP_FFI_STRING_LOSSY;
    if (!strcmp(k, "mem.UnsafeCell.new")) return OP_UCELL_NEW;
    if (!strcmp(k, "mem.UnsafeCell.get")) return OP_UCELL_GET;
    if (!strcmp(k, "mem.UnsafeCell.set")) return OP_UCELL_SET;
    if (!strcmp(k, "os.Host.stderr")) return OP_HOST_STDERR;
    if (!strcmp(k, "prelude.Bytes.tryZeros") || !strcmp(k, "prelude.ByteBuffer.tryNew")) return OP_BYTES_TRY_ZEROS;
    if (!strcmp(k, "alloc.Shared.tryNew") || !strcmp(k, "alloc.Local.tryNew")) return OP_SHARED_TRY_NEW;
    if (!strcmp(k, "task.BlockingPool.new")) return OP_BLOCKING_POOL_NEW;
    if (!strcmp(k, "task.BlockingPool.run")) return OP_BLOCKING_POOL_RUN;
    if (!strcmp(k, "ffi.HandleTable.new")) return OP_HANDLE_TABLE_NEW;
    if (!strcmp(k, "ffi.HandleTable.insert")) return OP_HANDLE_TABLE_INSERT;
    if (!strcmp(k, "ffi.HandleTable.with")) return OP_HANDLE_TABLE_WITH;
    if (!strcmp(k, "ffi.HandleTable.remove")) return OP_HANDLE_TABLE_REMOVE;
    if (!strcmp(k, "ffi.HandleTable.reclaim")) return OP_HANDLE_TABLE_RECLAIM;
    if (!strcmp(k, "ffi.HandleTable.close")) return OP_HANDLE_TABLE_CLOSE;
    if (!strcmp(k, "ffi.HandleTable.drop")) return OP_HANDLE_TABLE_DROP;
    if (!strcmp(k, "ffi.FfiHandle.raw")) return OP_HANDLE_RAW;
    if (!strcmp(k, "ffi.FfiHandle.drop")) return OP_HANDLE_DROP;
    if (!strcmp(k, "ffi.withAddress") || !strcmp(k, "ffi.withAddressConst")) return OP_WITH_ADDRESS;
    if (!strcmp(k, "task.cancelRequested")) return OP_TASK_CANCEL_REQUESTED;
    if (!strcmp(k, "mem.secureErase") || !strcmp(k, "mem.eraseFixed") || !strcmp(k, "mem.eraseBuffer")) return OP_SECURE_ERASE;
    if (!strcmp(k, "ffi.secureEraseRaw")) return OP_SECURE_ERASE_RAW;
    if (!strcmp(k, "task.threadPoolExecutor")) return OP_TASK_THREAD_POOL_EXECUTOR;
    if (!strcmp(k, "task.Executor.handoff")) return OP_TASK_HANDOFF;
    if (!strcmp(k, "array.Array.first")) return OP_ARRAY_FIRST;
    if (!strcmp(k, "array.Array.last")) return OP_ARRAY_LAST;
    if (!strcmp(k, "array.Array.tryWithCapacity")) return OP_ARRAY_TRY_WITH_CAPACITY;
    if (!strcmp(k, "array.Array.trySlice")) return OP_ARRAY_TRY_SLICE;
    if (!strcmp(k, "prelude.AllocError.wrap")) return OP_ALLOC_WRAP;
    if (!strcmp(k, "prelude.String.trySliceBytes")) return OP_STRING_TRY_SLICE_BYTES;
    if (!strcmp(k, "prelude.Bytes.trySlice")) return OP_BYTES_TRY_SLICE;
    if (!strcmp(k, "map.Map.tryClone")) return OP_MAP_TRY_CLONE;
    if (!strcmp(k, "map.Map.tryEntries")) return OP_MAP_TRY_ENTRIES;
    if (!strcmp(k, "map.tryEmpty")) return OP_MAP_TRY_EMPTY;
    if (!strcmp(k, "text.StringBuilder.tryNew")) return OP_STRING_BUILDER_TRY_NEW;
    if (!strcmp(k, "array.Array.tryMap")) return OP_ARRAY_TRY_MAP;
    if (!strcmp(k, "array.Array.tryFilter")) return OP_ARRAY_TRY_FILTER;
    if (!strcmp(k, "array.Array.tryInsertAt")) return OP_ARRAY_TRY_INSERT_AT;
    if (!strcmp(k, "alloc.Shared.tryGet") || !strcmp(k, "alloc.Local.tryGet")) return OP_SHARED_TRY_GET;
    if (!strcmp(k, "alloc.Shared.tryDowngrade")) return OP_SHARED_TRY_DOWNGRADE;
    if (!strcmp(k, "alloc.Box.tryNew")) return OP_BOX_TRY_NEW;
    if (!strcmp(k, "alloc.Box.get")) return OP_BOX_GET;
    if (!strcmp(k, "alloc.Box.set")) return OP_BOX_SET;
    if (!strcmp(k, "alloc.Box.with")) return OP_BOX_WITH;
    if (!strcmp(k, "alloc.Box.withMut")) return OP_BOX_WITH_MUT;
    if (!strcmp(k, "alloc.Box.into")) return OP_BOX_INTO;
    if (!strcmp(k, "prelude.String.tryChars")) return OP_STRING_TRY_CHARS;
    if (!strcmp(k, "array.trySortedBy") || !strcmp(k, "array.Array.trySorted")) return OP_ARRAY_TRY_SORTED_BY;
    if (!strcmp(k, "prelude.tryDebug")) return OP_DEBUG_TRY;
    if (!strcmp(k, "alloc.Arena.tryCreate")) return OP_ARENA_TRY_CREATE;
    if (!strcmp(k, "text.StringBuilder.tryFreeze")) return OP_STRING_BUILDER_TRY_FREEZE;
    if (!strcmp(k, "os.Args.getBytes")) return OP_ARGS_GET_BYTES;
    if (!strcmp(k, "os.OsString.tryClone")) return OP_OS_STRING_TRY_CLONE;
    if (!strcmp(k, "task.yieldNow")) return OP_TASK_YIELD_NOW;
    if (!strcmp(k, "map.seed")) return OP_MAP_SEED;
    if (!strcmp(k, "mem.UnsafeCell.atomicLoad")) return OP_UCELL_ATOMIC_LOAD;
    if (!strcmp(k, "mem.UnsafeCell.atomicStore")) return OP_UCELL_ATOMIC_STORE;
    if (!strcmp(k, "mem.UnsafeCell.atomicExchange")) return OP_UCELL_ATOMIC_EXCHANGE;
    if (!strcmp(k, "mem.UnsafeCell.atomicCompareExchange")) return OP_UCELL_ATOMIC_COMPARE_EXCHANGE;
    if (!strcmp(k, "mem.UnsafeCell.atomicAdd")) return OP_UCELL_ATOMIC_ADD;
    if (!strcmp(k, "mem.UnsafeCell.atomicSub")) return OP_UCELL_ATOMIC_SUB;
    if (!strcmp(k, "mem.UnsafeCell.atomicAnd")) return OP_UCELL_ATOMIC_AND;
    if (!strcmp(k, "mem.UnsafeCell.atomicOr")) return OP_UCELL_ATOMIC_OR;
    if (!strcmp(k, "mem.UnsafeCell.atomicXor")) return OP_UCELL_ATOMIC_XOR;
    if (!strcmp(k, "mem.uninit")) return OP_UNINIT_NEW;
    if (!strcmp(k, "mem.initialize")) return OP_UNINIT_INITIALIZE;
    if (!strcmp(k, "mem.borrowInitialized")) return OP_UNINIT_BORROW;
    if (!strcmp(k, "mem.borrowInitializedMut")) return OP_UNINIT_BORROW_MUT;
    if (!strcmp(k, "mem.takeInitialized")) return OP_UNINIT_TAKE;
    if (!strcmp(k, "mem.dropInitialized")) return OP_UNINIT_DROP;
    if (!strcmp(k, "mem.copyInitialized")) return OP_UNINIT_COPY;
    if (!strcmp(k, "prelude.ByteBuffer.set")) return OP_BYTE_BUFFER_SET;
    if (!strcmp(k, "prelude.ByteBuffer.copyFrom") || !strcmp(k, "prelude.ByteBuffer.copyFromString")) return OP_BYTE_BUFFER_COPY_FROM;
    if (!strcmp(k, "prelude.ByteBuffer.freeze")) return OP_BYTE_BUFFER_FREEZE;
    if (!strcmp(k, "prelude.ByteBuffer.freezeString")) return OP_BYTE_BUFFER_FREEZE_STRING;
    if (!strcmp(k, "array.Array.pushCopy")) return OP_ARRAY_PUSH_COPY;
    if (!strcmp(k, "secret.barrierU64")) return OP_SECRET_BARRIER_U64;
    if (!strcmp(k, "secret.maskNonZeroU64")) return OP_SECRET_MASK_NONZERO_U64;
    if (!strcmp(k, "secret.maskLtU64")) return OP_SECRET_MASK_LT_U64;
    if (!strcmp(k, "secret.selectU64")) return OP_SECRET_SELECT_U64;
    if (!strcmp(k, "secret.eqBytes") || !strcmp(k, "secret.eqUnits") || !strcmp(k, "secret.eqUnitsPublic")) return OP_SECRET_EQ_BYTES;
    if (!strcmp(k, "secret.declassifyBytes")) return OP_SECRET_DECLASSIFY_BYTES;
    if (!strcmp(k, "math.toBits")) return OP_MATH_TO_BITS;
    if (!strcmp(k, "math.fromBits")) return OP_MATH_FROM_BITS;
    if (!strcmp(k, "alloc.Block.tryNew")) return OP_BLOCK_TRY_NEW;
    if (!strcmp(k, "alloc.Block.len")) return OP_BLOCK_LEN;
    if (!strcmp(k, "alloc.Block.get")) return OP_BLOCK_GET;
    if (!strcmp(k, "alloc.Block.set")) return OP_BLOCK_SET;
    if (!strcmp(k, "alloc.AllocatorHandle.reset")) return OP_ALLOCATOR_RESET;
    if (!strcmp(k, "alloc.AllocatorHandle.close")) return OP_ALLOCATOR_CLOSE;
    if (!strcmp(k, "secret.unitsOf") || !strcmp(k, "secret.unitsOfString") || !strcmp(k, "secret.copyUnits")) return OP_SECRET_UNITS_OF;
    if (!strcmp(k, "sync.Mutex.tryNew")) return OP_MUTEX_TRY_NEW;
    if (!strcmp(k, "sync.Mutex.withLockIfAvailable")) return OP_MUTEX_WITH_LOCK_IF_AVAILABLE;
    if (!strcmp(k, "sync.Mutex.withLock")) return OP_MUTEX_WITH_LOCK;
    if (!strcmp(k, "task.waitAny")) return OP_TASK_WAIT_ANY;
    if (!strcmp(k, "sync.Mutex.isHeldByCurrentThread")) return OP_MUTEX_HELD_HERE;
    if (!strcmp(k, "prelude.Bytes.pushTo")) return OP_ARRAY_PUSH_BYTES;
    if (!strcmp(k, "array.generate")) return OP_FIXED_GENERATE;
    if (!strcmp(k, "array.fromArray")) return OP_FIXED_FROM_ARRAY;
    if (!strcmp(k, "array.fromArrayMove")) return OP_FIXED_FROM_ARRAY_MOVE;
    if (!strcmp(k, "array.toBytes")) return OP_FIXED_TO_BYTES;
    if (!strcmp(k, "prelude.Bytes.toFixed")) return OP_BYTES_TO_FIXED;
    if (!strcmp(k, "prelude.ByteBuffer.getU64")) return OP_BYTE_BUFFER_GET_U64;
    if (!strcmp(k, "prelude.ByteBuffer.setU64")) return OP_BYTE_BUFFER_SET_U64;
    if (!strcmp(k, "prelude.u64.mulHigh")) return OP_U64_MUL_HIGH;
    if (!strcmp(k, "task.sleepFuture")) return OP_TASK_SLEEP_UNTIL;
    if (!strcmp(k, "task.Executor.driver")) return OP_EXECUTOR_DRIVER;
    if (!strcmp(k, "task.Driver.spawn")) return OP_DRIVER_SPAWN;
    if (!strcmp(k, "task.Driver.pollCode")) return OP_DRIVER_POLL;
    if (!strcmp(k, "task.Driver.nextDeadlineNs")) return OP_DRIVER_NEXT_DEADLINE;
    if (!strcmp(k, "task.Driver.closeOpen")) return OP_DRIVER_CLOSE;
    if (!strcmp(k, "task.Driver.waker")) return OP_DRIVER_WAKER;
    if (!strcmp(k, "task.Waker.wake")) return OP_WAKER_WAKE;
    if (!strcmp(k, "time/core.monotonicNanos")) return OP_MONOTONIC_NANOS;
    if (!strcmp(k, "sync.openChannel")) return OP_CHANNEL_OPEN;
    if (!strcmp(k, "sync.Sender.receiver")) return OP_CHANNEL_RECEIVER;
    if (!strcmp(k, "sync.Sender.store")) return OP_CHANNEL_STORE;
    if (!strcmp(k, "sync.Receiver.tryRecv")) return OP_CHANNEL_TRY_RECV;
    if (!strcmp(k, "sync.Sender.sendWait")) return OP_CHANNEL_SEND_WAIT;
    if (!strcmp(k, "sync.Receiver.recvWait")) return OP_CHANNEL_RECV_WAIT;
    if (!strcmp(k, "prelude.String.withUtf8")) return OP_STRING_WITH_UTF8;
    if (!strcmp(k, "alloc.Shared.replace") || !strcmp(k, "alloc.Local.replace")) return OP_SHARED_REPLACE;
    if (!strcmp(k, "sync.Mutex.replace")) return OP_MUTEX_REPLACE;
    if (!strcmp(k, "ffi.Pin.withMut")) return OP_PIN_WITH_MUT;
    if (!strcmp(k, "array.Array.trySortBy") || !strcmp(k, "array.Array.trySort")) return OP_ARRAY_TRY_SORT_BY;
    const char* dot = strrchr(k, '.');
    if (dot) {
        const char* m = dot + 1;
        if (!strcmp(m, "equals")) return OP_EQUALS;
        if (!strcmp(m, "compareTo")) return OP_COMPARE_TO;
        if (!strcmp(m, "hash")) return OP_HASH;
        if (!strcmp(m, "wrappingAdd")) return OP_WRAPPING_ADD;
        if (!strcmp(m, "wrappingSub")) return OP_WRAPPING_SUB;
        if (!strcmp(m, "wrappingMul")) return OP_WRAPPING_MUL;
        if (!strcmp(m, "wrappingShiftLeft")) return OP_WRAPPING_SHL;
        if (!strcmp(m, "wrappingShiftRight")) return OP_WRAPPING_SHR;
        if (!strcmp(m, "rotateLeft")) return OP_ROTATE_LEFT;
        if (!strcmp(m, "rotateRight")) return OP_ROTATE_RIGHT;
    }
    if (!strncmp(k, "build.", 6)) return OP_BUILD_ONLY;
    return -1;
}
#endif
#endif
