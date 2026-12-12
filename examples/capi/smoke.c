#include "aim_sdk.h"
#include <stdio.h>
#include <string.h>
#include <unistd.h>

static volatile int done;
static volatile int code;
static char data[512];
static char err[512];

static void on_result(int c, const char *d, const char *e, void *user_data) {
    (void)user_data;
    code = c;
    snprintf(data, sizeof(data), "%s", d ? d : "");
    snprintf(err, sizeof(err), "%s", e ? e : "");
    done = 1;
}

static int wait_result(int loops) {
    for (int i = 0; i < loops && !done; i++) usleep(10000);
    return done;
}

int main(void) {
    char *v = aim_sdk_version();
    printf("version=%s\n", v);
    aim_sdk_free_string(v);

    int rc = aim_sdk_call("GetSdkVersion", "[]", "op-c", on_result, NULL);
    if (rc != 0 || !wait_result(300) || code != 0 || strcmp(data, "v0.1.0") != 0) {
        fprintf(stderr, "GetSdkVersion failed rc=%d code=%d data=%s err=%s\n", rc, code, data, err);
        return 1;
    }

    done = 0;
    rc = aim_sdk_call("NoSuchMethod", "[]", "op-c", on_result, NULL);
    if (rc != 0 || !wait_result(300) || code == 0) {
        fprintf(stderr, "unknown method did not fail rc=%d code=%d\n", rc, code);
        return 2;
    }

    if (aim_sdk_init("{}", "op-c") == 0) {
        fprintf(stderr, "invalid config unexpectedly initialized\n");
        return 3;
    }

    puts("C ABI smoke PASS");
    return 0;
}
