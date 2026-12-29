/*
 * Android JNI 桥：把 Kotlin 调用转给 Go Core 的 C ABI（capi/unified.go）。
 *
 * 设计：
 *   - 每个 call 创建一个 Java 回调对象的全局引用，Go 回调时转成 onResult(code, data, err)。
 *   - 事件/媒体命令用两个全局回调对象，进程内各一份。
 *   - 所有 Go 回调线程都可能不是 JVM 线程，必须 AttachCurrentThread。
 */
#include <jni.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>

#include "aim_unified.h"

static JavaVM *g_vm = NULL;
static pthread_mutex_t g_lock = PTHREAD_MUTEX_INITIALIZER;

static jobject g_event_cb = NULL;
static jmethodID g_event_mid = NULL;
static jobject g_engine_cb = NULL;
static jmethodID g_engine_mid = NULL;
static jmethodID g_reply_mid = NULL;
static jclass g_result_cls = NULL;
static jmethodID g_result_mid = NULL;
static jclass g_string_cls = NULL;
static jmethodID g_string_utf8_ctor = NULL;
static jstring g_utf8_charset = NULL;

static JNIEnv *get_env(void) {
    JNIEnv *env = NULL;
    if (g_vm == NULL) return NULL;
    jint rc = (*g_vm)->GetEnv(g_vm, (void **)&env, JNI_VERSION_1_6);
    if (rc == JNI_EDETACHED) {
        if ((*g_vm)->AttachCurrentThread(g_vm, &env, NULL) != JNI_OK) return NULL;
    }
    return env;
}

/* JNI 的 NewStringUTF / GetStringUTFChars 使用 modified UTF-8，emoji/四字节
 * 字符会损坏，含非 BMP 字符的消息文本也不能直接传回 Go。统一走标准 UTF-8
 * 与 java.lang.String(byte[], "UTF-8")，保证中文与 emoji 双向无损。 */
static jstring new_string(JNIEnv *env, const char *s) {
    if (s == NULL) return NULL;
    if (g_string_cls == NULL || g_string_utf8_ctor == NULL || g_utf8_charset == NULL) {
        return (*env)->NewStringUTF(env, s);
    }
    jsize len = (jsize)strlen(s);
    jbyteArray bytes = (*env)->NewByteArray(env, len);
    if (bytes == NULL) return NULL;
    (*env)->SetByteArrayRegion(env, bytes, 0, len, (const jbyte *)s);
    jstring result = (jstring)(*env)->NewObject(env, g_string_cls, g_string_utf8_ctor, bytes, g_utf8_charset);
    (*env)->DeleteLocalRef(env, bytes);
    return result;
}

static char *jstring_to_cstr(JNIEnv *env, jstring jstr) {
    if (jstr == NULL) return NULL;
    if (g_string_cls == NULL) {
        const char *fallback = (*env)->GetStringUTFChars(env, jstr, NULL);
        if (fallback == NULL) return NULL;
        char *copy = strdup(fallback);
        (*env)->ReleaseStringUTFChars(env, jstr, fallback);
        return copy;
    }
    jmethodID get_bytes = (*env)->GetMethodID(env, g_string_cls, "getBytes", "(Ljava/lang/String;)[B");
    if (get_bytes == NULL || g_utf8_charset == NULL) {
        const char *fallback = (*env)->GetStringUTFChars(env, jstr, NULL);
        if (fallback == NULL) return NULL;
        char *copy = strdup(fallback);
        (*env)->ReleaseStringUTFChars(env, jstr, fallback);
        return copy;
    }
    jbyteArray bytes = (jbyteArray)(*env)->CallObjectMethod(env, jstr, get_bytes, g_utf8_charset);
    if (bytes == NULL || (*env)->ExceptionCheck(env)) {
        if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
        return NULL;
    }
    jsize len = (*env)->GetArrayLength(env, bytes);
    char *out = (char *)malloc((size_t)len + 1);
    if (out != NULL) {
        (*env)->GetByteArrayRegion(env, bytes, 0, len, (jbyte *)out);
        out[len] = '\0';
    }
    (*env)->DeleteLocalRef(env, bytes);
    return out;
}

static void free_cstr(char *s) {
    if (s != NULL) free(s);
}

static void release_global(JNIEnv *env, jobject obj) {
    if (obj != NULL) (*env)->DeleteGlobalRef(env, obj);
}

/* ---- call 结果回调 ---- */
static void result_trampoline(int code, const char *data, const char *err_msg, void *user_data) {
    jobject cb = (jobject)user_data;
    JNIEnv *env = get_env();
    if (env == NULL || cb == NULL || g_result_mid == NULL || g_result_cls == NULL) {
        if (env != NULL && cb != NULL) release_global(env, cb);
        return;
    }
    jstring jdata = new_string(env, data);
    jstring jerr = new_string(env, err_msg);
    (*env)->CallVoidMethod(env, cb, g_result_mid, (jint)code, jdata, jerr);
    if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
    if (jdata) (*env)->DeleteLocalRef(env, jdata);
    if (jerr) (*env)->DeleteLocalRef(env, jerr);
    release_global(env, cb);
}

/* ---- 事件回调 ---- */
static void event_trampoline(const char *event_json, void *user_data) {
    (void)user_data;
    JNIEnv *env = get_env();
    if (env == NULL) return;
    pthread_mutex_lock(&g_lock);
    jobject cb = g_event_cb;
    jmethodID mid = g_event_mid;
    pthread_mutex_unlock(&g_lock);
    if (cb == NULL || mid == NULL) return;
    jstring j = new_string(env, event_json);
    (*env)->CallVoidMethod(env, cb, mid, j);
    if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
    if (j) (*env)->DeleteLocalRef(env, j);
}

/* ---- 媒体命令回调 ---- */
static void engine_trampoline(int cmd_id, const char *method, const char *params_json, void *user_data) {
    (void)user_data;
    JNIEnv *env = get_env();
    if (env == NULL) return;
    pthread_mutex_lock(&g_lock);
    jobject cb = g_engine_cb;
    jmethodID mid = g_engine_mid;
    pthread_mutex_unlock(&g_lock);
    if (cb == NULL || mid == NULL) {
        aim_unified_engine_reply(cmd_id, "{}", "no android media engine");
        return;
    }
    jstring jm = new_string(env, method);
    jstring jp = new_string(env, params_json);
    (*env)->CallVoidMethod(env, cb, mid, (jint)cmd_id, jm, jp);
    if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
    if (jm) (*env)->DeleteLocalRef(env, jm);
    if (jp) (*env)->DeleteLocalRef(env, jp);
}

JNIEXPORT jint JNICALL JNI_OnLoad(JavaVM *vm, void *reserved) {
    (void)reserved;
    g_vm = vm;
    JNIEnv *env = get_env();
    if (env != NULL) {
        jclass sc = (*env)->FindClass(env, "java/lang/String");
        if (sc != NULL) {
            g_string_cls = (jclass)(*env)->NewGlobalRef(env, sc);
            g_string_utf8_ctor = (*env)->GetMethodID(env, sc, "<init>", "([BLjava/lang/String;)V");
            (*env)->DeleteLocalRef(env, sc);
        }
        jstring cs = (*env)->NewStringUTF(env, "UTF-8");
        if (cs != NULL) {
            g_utf8_charset = (jstring)(*env)->NewGlobalRef(env, cs);
            (*env)->DeleteLocalRef(env, cs);
        }
    }
    return JNI_VERSION_1_6;
}

JNIEXPORT void JNICALL
Java_im_aim_sdk_AimNative_nativeInit(JNIEnv *env, jclass cls, jobject eventCb, jobject engineCb) {
    pthread_mutex_lock(&g_lock);
    release_global(env, g_event_cb);
    release_global(env, g_engine_cb);
    g_event_cb = (*env)->NewGlobalRef(env, eventCb);
    g_engine_cb = (*env)->NewGlobalRef(env, engineCb);
    if (g_event_cb != NULL) {
        jclass c = (*env)->GetObjectClass(env, g_event_cb);
        g_event_mid = (*env)->GetMethodID(env, c, "onEvent", "(Ljava/lang/String;)V");
        (*env)->DeleteLocalRef(env, c);
    }
    if (g_engine_cb != NULL) {
        jclass c = (*env)->GetObjectClass(env, g_engine_cb);
        g_engine_mid = (*env)->GetMethodID(env, c, "onCommand", "(ILjava/lang/String;Ljava/lang/String;)V");
        (*env)->DeleteLocalRef(env, c);
    }
    if (g_result_cls == NULL) {
        jclass rc = (*env)->FindClass(env, "im/aim/sdk/AimResultCallback");
        if (rc != NULL) {
            g_result_cls = (jclass)(*env)->NewGlobalRef(env, rc);
            g_result_mid = (*env)->GetMethodID(env, rc, "onResult", "(ILjava/lang/String;Ljava/lang/String;)V");
            (*env)->DeleteLocalRef(env, rc);
        }
    }
    pthread_mutex_unlock(&g_lock);
    aim_unified_set_event_callback(event_trampoline, NULL);
    aim_unified_set_engine_callback(engine_trampoline, NULL);
}

JNIEXPORT jstring JNICALL
Java_im_aim_sdk_AimNative_nativeVersion(JNIEnv *env, jclass cls) {
    (void)cls;
    char *v = aim_sdk_version();
    jstring result = new_string(env, v != NULL ? v : "");
    free_cstr(v);
    return result;
}

JNIEXPORT jstring JNICALL
Java_im_aim_sdk_AimNative_nativeOpen(JNIEnv *env, jclass cls, jstring configJson) {
    (void)cls;
    char *cfg = jstring_to_cstr(env, configJson);
    if (cfg == NULL) return NULL;
    char *out = aim_unified_open(cfg);
    free_cstr(cfg);
    jstring result = new_string(env, out);
    free(out);
    return result;
}

JNIEXPORT jstring JNICALL
Java_im_aim_sdk_AimNative_nativeClose(JNIEnv *env, jclass cls, jstring handle) {
    (void)cls;
    char *h = jstring_to_cstr(env, handle);
    if (h == NULL) return NULL;
    char *out = aim_unified_close(h);
    free_cstr(h);
    jstring result = new_string(env, out);
    free(out);
    return result;
}

JNIEXPORT void JNICALL
Java_im_aim_sdk_AimNative_nativeCall(JNIEnv *env, jclass cls, jstring handle, jstring method,
                                     jstring argsJson, jobject callback) {
    (void)cls;
    char *h = jstring_to_cstr(env, handle);
    char *m = jstring_to_cstr(env, method);
    char *a = jstring_to_cstr(env, argsJson);
    jobject cb = (*env)->NewGlobalRef(env, callback);
    if (h != NULL && m != NULL && a != NULL) {
        aim_unified_call(h, m, a, result_trampoline, (void *)cb);
    } else {
        /* 参数解码失败时不能静默丢弃回调，否则 Kotlin suspend 会永久挂起。 */
        result_trampoline(4001, "", "{\"code\":4001,\"kind\":\"invalid_argument\",\"message\":\"invalid UTF-8 argument\",\"retryable\":false}", (void *)cb);
    }
    free_cstr(h);
    free_cstr(m);
    free_cstr(a);
}

JNIEXPORT jstring JNICALL
Java_im_aim_sdk_AimNative_nativeEngineEvent(JNIEnv *env, jclass cls, jstring handle, jstring eventJson) {
    (void)cls;
    char *h = jstring_to_cstr(env, handle);
    char *e = jstring_to_cstr(env, eventJson);
    if (h == NULL || e == NULL) {
        free_cstr(h);
        free_cstr(e);
        return NULL;
    }
    char *out = aim_unified_engine_event(h, e);
    free_cstr(h);
    free_cstr(e);
    jstring result = new_string(env, out);
    free(out);
    return result;
}

JNIEXPORT void JNICALL
Java_im_aim_sdk_AimNative_nativeEngineReply(JNIEnv *env, jclass cls, jint cmdId, jstring resultJson,
                                            jstring errMsg) {
    (void)cls;
    char *r = jstring_to_cstr(env, resultJson);
    char *e = jstring_to_cstr(env, errMsg);
    aim_unified_engine_reply((int)cmdId, r ? r : "{}", e);
    free_cstr(r);
    free_cstr(e);
}
