#ifndef AIM_UNIFIED_H
#define AIM_UNIFIED_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

/* 与 capi/unified.go 中的 //export 一一对应；任何签名变更都要同步两边。 */

/* call 结果回调：code=0 表示成功，data 是方法结果 JSON，errMsg 是统一错误 JSON。 */
typedef void (*aim_unified_result_cb)(int code, const char *data, const char *err_msg, void *user_data);

/* 事件回调：event_json 是统一事件信封 JSON。 */
typedef void (*aim_unified_event_cb)(const char *event_json, void *user_data);

/* 媒体命令回调：平台用 LiveKit SDK 执行，然后 aim_unified_engine_reply 回灌。 */
typedef void (*aim_unified_engine_cb)(int cmd_id, const char *method, const char *params_json, void *user_data);

/* SDK Core 版本号（如 v27.1.0-beta），调用方用 free() 释放。 */
char *aim_sdk_version(void);

void aim_unified_set_event_callback(aim_unified_event_cb cb, void *user_data);
void aim_unified_set_engine_callback(aim_unified_engine_cb cb, void *user_data);

/* open/close 是同步的，返回结果 JSON（调用方用 free() 释放）。 */
char *aim_unified_open(const char *config_json);
char *aim_unified_close(const char *handle);

/* call 是异步的：立即返回，结果通过 result_cb 送回。 */
void aim_unified_call(const char *handle, const char *method, const char *args_json,
                      aim_unified_result_cb cb, void *user_data);

/* 平台把媒体事件回灌给 Core。 */
char *aim_unified_engine_event(const char *handle, const char *event_json);
void aim_unified_engine_reply(int cmd_id, const char *result_json, const char *err_msg);

#ifdef __cplusplus
}
#endif

#endif /* AIM_UNIFIED_H */
