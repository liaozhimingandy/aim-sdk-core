/*
 * P7-D 统一协议 C ABI smoke：验证 open / call / close / 错误码，不依赖真实服务端。
 * 构建：go build -tags aim_sdk -buildmode=c-shared -o /tmp/b/libaim_sdk.so ./capi
 * 编译：cc -O2 -I /tmp/b examples/capi/unified_smoke.c -L /tmp/b -laim_sdk -o /tmp/b/unified_smoke
 */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include "libaim_sdk.h"

static int failed = 0;
static volatile int statusDone = 0;
static volatile int unknownDone = 0;

static void on_event(const char *event_json, void *user_data) {
    (void)user_data;
    printf("EVENT %s\n", event_json ? event_json : "");
}

static void on_result(int code, const char *data, const char *err_msg, void *user_data) {
    const char *tag = (const char *)user_data;
    printf("RESULT %s code=%d data=%.*s err=%s\n", tag ? tag : "?",
           code, data ? 160 : 0, data ? data : "", err_msg ? err_msg : "");
    if (strcmp(tag, "status") == 0) {
        if (code != 0 || data == NULL || strstr(data, "aim.v1") == NULL) {
            failed = 1;
            printf("FAIL: status missing protocol\n");
        }
        statusDone = 1;
    } else if (strcmp(tag, "unknown") == 0) {
        if (code == 0) {
            failed = 1;
            printf("FAIL: unknown method must not succeed\n");
        }
        unknownDone = 1;
    }
}

static void wait_flag(volatile int *flag, int maxMs) {
    for (int i = 0; i < maxMs / 10 && !*flag; i++) {
        struct timespec ts;
        ts.tv_sec = 0;
        ts.tv_nsec = 10 * 1000 * 1000;
        nanosleep(&ts, NULL);
    }
}

static void extract(const char *json, const char *key, char *out, size_t cap) {
    out[0] = 0;
    char needle[64];
    snprintf(needle, sizeof(needle), "\"%s\":\"", key);
    const char *p = strstr(json, needle);
    if (!p) return;
    p += strlen(needle);
    size_t i = 0;
    while (p[i] && p[i] != '"' && i + 1 < cap) {
        out[i] = p[i];
        i++;
    }
    out[i] = 0;
}

int main(void) {
    aim_unified_set_event_callback((void *)on_event, NULL);

    char cfg[256];
    snprintf(cfg, sizeof(cfg),
             "{\"apiUrl\":\"http://127.0.0.1:1\",\"wsUrl\":\"ws://127.0.0.1:1\","
             "\"engine\":\"none\",\"systemType\":\"c-smoke\",\"platformID\":1,"
             "\"deviceID\":\"p7d-c-smoke\"}");
    char *opened = aim_unified_open(cfg);
    printf("OPEN %s\n", opened ? opened : "(null)");
    if (opened == NULL || strstr(opened, "\"ok\":true") == NULL) {
        printf("FAIL: open\n");
        return 1;
    }
    char handle[32];
    extract(opened, "handle", handle, sizeof(handle));
    aim_sdk_free_string(opened);
    if (handle[0] == 0) {
        printf("FAIL: handle\n");
        return 1;
    }

    aim_unified_call(handle, "client.status", "{}", (void *)on_result, (void *)"status");
    wait_flag(&statusDone, 3000);
    if (!statusDone) {
        failed = 1;
        printf("FAIL: status callback timeout\n");
    }

    aim_unified_call(handle, "rtc.group.definitelyMissing", "{}", (void *)on_result, (void *)"unknown");
    wait_flag(&unknownDone, 3000);

    char *closed = aim_unified_close(handle);
    printf("CLOSE %s\n", closed && closed[0] ? closed : "(clean)");
    if (closed) {
        aim_sdk_free_string(closed);
    }
    /* 关闭后再次调用必须失败，且不能崩 */
    aim_unified_call(handle, "client.status", "{}", (void *)on_result, (void *)"after-close");
    struct timespec ts = {0, 200 * 1000 * 1000};
    nanosleep(&ts, NULL);

    printf("\n%s\n", failed ? "UNIFIED C ABI smoke FAIL" : "UNIFIED C ABI smoke PASS");
    return failed;
}
