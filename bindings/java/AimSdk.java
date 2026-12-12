package aim.sdk;

import com.sun.jna.Library;
import com.sun.jna.Native;
import com.sun.jna.Pointer;
import com.sun.jna.Callback;

import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicLong;

/**
 * JNA wrapper for the AIM SDK C ABI. Requires jna.jar on the classpath and the
 * native library on java.library.path.
 */
public final class AimSdk {
    public interface EventCallback extends Callback {
        void invoke(Pointer eventJson, Pointer userData);
    }

    public interface ResultCallback extends Callback {
        void invoke(int code, Pointer data, Pointer errMsg, Pointer userData);
    }

    private interface Lib extends Library {
        Pointer aim_sdk_version();
        void aim_sdk_free_string(Pointer value);
        void aim_sdk_set_event_callback(EventCallback cb, Pointer userData);
        int aim_sdk_init(String configJson, String operationId);
        void aim_sdk_uninit(String operationId);
        int aim_sdk_login(String userId, String token, String operationId,
                          ResultCallback cb, Pointer userData);
        int aim_sdk_logout(String operationId, ResultCallback cb, Pointer userData);
        int aim_sdk_call(String method, String argsJson, String operationId,
                         ResultCallback cb, Pointer userData);
        int aim_sdk_get_login_status(String operationId);
        Pointer aim_sdk_get_login_user_id();
    }

    public static final class CallResult {
        private final int code;
        private final String data;
        private final String errMsg;
        public CallResult(int code, String data, String errMsg) {
            this.code = code; this.data = data; this.errMsg = errMsg;
        }
        public int code() { return code; }
        public String data() { return data; }
        public String errMsg() { return errMsg; }
    }

    private final Lib lib;
    private final Map<Long, ResultCallback> pending = new ConcurrentHashMap<>();
    private final AtomicLong nextToken = new AtomicLong(1);
    private EventCallback eventCallback;

    public AimSdk() {
        this.lib = Native.load("aim_sdk", Lib.class);
    }

    public String version() {
        Pointer p = lib.aim_sdk_version();
        try { return p.getString(0); }
        finally { lib.aim_sdk_free_string(p); }
    }

    public void onEvent(java.util.function.Consumer<String> handler) {
        if (handler == null) {
            eventCallback = null;
            lib.aim_sdk_set_event_callback(null, Pointer.NULL);
            return;
        }
        eventCallback = (json, userData) -> {
            try { handler.accept(json.getString(0)); }
            catch (RuntimeException ignored) { }
        };
        lib.aim_sdk_set_event_callback(eventCallback, Pointer.NULL);
    }

    public int init(String configJson, String operationId) {
        return lib.aim_sdk_init(configJson, operationId);
    }

    public void uninit(String operationId) {
        lib.aim_sdk_uninit(operationId);
    }

    public int call(String method, String argsJson, String operationId,
                    java.util.function.BiConsumer<Integer, CallResult> callback) {
        long token = nextToken.getAndIncrement();
        ResultCallback cb = (code, data, errMsg, userData) -> {
            pending.remove(token);
            CallResult r = new CallResult(code,
                    data == null ? "" : data.getString(0),
                    errMsg == null ? "" : errMsg.getString(0));
            if (callback != null) callback.accept(code, r);
        };
        pending.put(token, cb);
        // JNA keeps a strong reference to the callback for the duration of the native call,
        // and pending keeps it alive until the asynchronous result arrives.
        return lib.aim_sdk_call(method, argsJson, operationId, cb,
                Pointer.NULL);
    }

    public CallResult callSync(String method, String argsJson, String operationId, long timeoutMs)
            throws InterruptedException {
        CountDownLatch latch = new CountDownLatch(1);
        java.util.concurrent.atomic.AtomicReference<CallResult> result =
                new java.util.concurrent.atomic.AtomicReference<>();
        int rc = call(method, argsJson, operationId, (code, r) -> {
            result.set(r);
            latch.countDown();
        });
        if (rc != 0) return new CallResult(rc, "", "local error " + rc);
        if (!latch.await(timeoutMs, TimeUnit.MILLISECONDS)) {
            return new CallResult(-1, "", "timeout after " + timeoutMs + "ms");
        }
        return result.get();
    }

    public int login(String userId, String token, String operationId,
                     java.util.function.BiConsumer<Integer, CallResult> callback) {
        long tokenId = nextToken.getAndIncrement();
        ResultCallback cb = (code, data, errMsg, userData) -> {
            pending.remove(tokenId);
            CallResult r = new CallResult(code,
                    data == null ? "" : data.getString(0),
                    errMsg == null ? "" : errMsg.getString(0));
            if (callback != null) callback.accept(code, r);
        };
        pending.put(tokenId, cb);
        return lib.aim_sdk_login(userId, token, operationId, cb, Pointer.NULL);
    }

    public CallResult logoutSync(String operationId, long timeoutMs) throws InterruptedException {
        CountDownLatch latch = new CountDownLatch(1);
        java.util.concurrent.atomic.AtomicReference<CallResult> result =
                new java.util.concurrent.atomic.AtomicReference<>();
        long tokenId = nextToken.getAndIncrement();
        ResultCallback cb = (code, data, errMsg, userData) -> {
            pending.remove(tokenId);
            result.set(new CallResult(code,
                    data == null ? "" : data.getString(0),
                    errMsg == null ? "" : errMsg.getString(0)));
            latch.countDown();
        };
        pending.put(tokenId, cb);
        int rc = lib.aim_sdk_logout(operationId, cb, Pointer.NULL);
        if (rc != 0) return new CallResult(rc, "", "local error " + rc);
        if (!latch.await(timeoutMs, TimeUnit.MILLISECONDS)) {
            return new CallResult(-1, "", "timeout after " + timeoutMs + "ms");
        }
        return result.get();
    }

    public int loginStatus(String operationId) {
        return lib.aim_sdk_get_login_status(operationId);
    }

    public String loginUserId() {
        Pointer p = lib.aim_sdk_get_login_user_id();
        try { return p == null ? "" : p.getString(0); }
        finally { if (p != null) lib.aim_sdk_free_string(p); }
    }
}
