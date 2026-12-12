/*
 * AIM SDK C ABI.
 *
 * Stable, language-neutral entry point for C, C++, C#, Python (ctypes),
 * Java (JNA), Rust and Qt. All strings are UTF-8. Strings passed to callbacks
 * are owned by the SDK and are only valid for the duration of the callback;
 * copy them if you need to keep them.
 */
#ifndef AIM_SDK_H
#define AIM_SDK_H

#ifdef __cplusplus
extern "C" {
#endif

#if defined(_WIN32)
#  if defined(AIM_SDK_BUILD)
#    define AIM_API __declspec(dllexport)
#  else
#    define AIM_API __declspec(dllimport)
#  endif
#else
#  define AIM_API __attribute__((visibility("default")))
#endif

typedef void (*aim_event_cb)(const char *event_json, void *user_data);
typedef void (*aim_result_cb)(int code, const char *data,
                              const char *err_msg, void *user_data);

/* Returns the SDK version. Free with aim_sdk_free_string. */
AIM_API char *aim_sdk_version(void);

AIM_API void aim_sdk_free_string(char *value);

/*
 * Registers the global event callback. It receives JSON such as
 *   {"event":"OnRecvNewMessage","data":{...}}
 * Call before aim_sdk_init if you do not want to miss connection events.
 */
AIM_API void aim_sdk_set_event_callback(aim_event_cb cb, void *user_data);

/*
 * Initializes the SDK. config_json is the same JSON accepted by the Go InitSDK.
 * Returns 0 on success, -1 for invalid arguments, -2 for initialization failure.
 */
AIM_API int aim_sdk_init(const char *config_json, const char *operation_id);

AIM_API void aim_sdk_uninit(const char *operation_id);

AIM_API int aim_sdk_login(const char *user_id, const char *token,
                          const char *operation_id, aim_result_cb cb,
                          void *user_data);

AIM_API int aim_sdk_logout(const char *operation_id, aim_result_cb cb,
                           void *user_data);

/*
 * Generic API call. method is the exported Go function name, for example
 * "GetAllConversationList" or "SendMessage". args_json is a JSON array of
 * parameters after callback/operation_id.
 *
 * Callback-style methods deliver their result asynchronously through cb.
 * Synchronous methods also deliver through cb, on a worker goroutine.
 * Returns 0 when accepted, negative on local argument errors.
 */
AIM_API int aim_sdk_call(const char *method, const char *args_json,
                         const char *operation_id, aim_result_cb cb,
                         void *user_data);

AIM_API int aim_sdk_get_login_status(const char *operation_id);
AIM_API char *aim_sdk_get_login_user_id(void);

#ifdef __cplusplus
}
#endif

#endif /* AIM_SDK_H */
