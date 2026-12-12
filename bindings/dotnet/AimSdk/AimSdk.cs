using System;
using System.Collections.Concurrent;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;

namespace Aim.Sdk;

/// <summary>
/// P/Invoke wrapper for the AIM SDK C ABI. Works on Windows, Linux and macOS
/// when the matching native library is next to the application or on the loader path.
/// </summary>
public sealed class AimSdk : IDisposable
{
    [UnmanagedFunctionPointer(CallingConvention.Cdecl)]
    public delegate void EventCallback(IntPtr eventJson, IntPtr userData);

    [UnmanagedFunctionPointer(CallingConvention.Cdecl)]
    public delegate void ResultCallback(int code, IntPtr data, IntPtr errMsg, IntPtr userData);

    [DllImport("aim_sdk", CallingConvention = CallingConvention.Cdecl)]
    private static extern IntPtr aim_sdk_version();

    [DllImport("aim_sdk", CallingConvention = CallingConvention.Cdecl)]
    private static extern void aim_sdk_free_string(IntPtr value);

    [DllImport("aim_sdk", CallingConvention = CallingConvention.Cdecl)]
    private static extern void aim_sdk_set_event_callback(EventCallback cb, IntPtr userData);

    [DllImport("aim_sdk", CallingConvention = CallingConvention.Cdecl)]
    private static extern int aim_sdk_init([MarshalAs(UnmanagedType.LPUTF8Str)] string configJson, [MarshalAs(UnmanagedType.LPUTF8Str)] string operationId);

    [DllImport("aim_sdk", CallingConvention = CallingConvention.Cdecl)]
    private static extern void aim_sdk_uninit([MarshalAs(UnmanagedType.LPUTF8Str)] string operationId);

    [DllImport("aim_sdk", CallingConvention = CallingConvention.Cdecl)]
    private static extern int aim_sdk_login([MarshalAs(UnmanagedType.LPUTF8Str)] string userId, [MarshalAs(UnmanagedType.LPUTF8Str)] string token, [MarshalAs(UnmanagedType.LPUTF8Str)] string operationId,
        ResultCallback cb, IntPtr userData);

    [DllImport("aim_sdk", CallingConvention = CallingConvention.Cdecl)]
    private static extern int aim_sdk_logout([MarshalAs(UnmanagedType.LPUTF8Str)] string operationId, ResultCallback cb, IntPtr userData);

    [DllImport("aim_sdk", CallingConvention = CallingConvention.Cdecl)]
    private static extern int aim_sdk_call([MarshalAs(UnmanagedType.LPUTF8Str)] string method, [MarshalAs(UnmanagedType.LPUTF8Str)] string argsJson, [MarshalAs(UnmanagedType.LPUTF8Str)] string operationId,
        ResultCallback cb, IntPtr userData);

    [DllImport("aim_sdk", CallingConvention = CallingConvention.Cdecl)]
    private static extern int aim_sdk_get_login_status([MarshalAs(UnmanagedType.LPUTF8Str)] string operationId);

    [DllImport("aim_sdk", CallingConvention = CallingConvention.Cdecl)]
    private static extern IntPtr aim_sdk_get_login_user_id();

    private static readonly ConcurrentDictionary<IntPtr, CallState> Pending = new();
    private static EventCallback? _eventCallback;
    private static Action<string>? _eventHandler;

    public string Version()
    {
        var ptr = aim_sdk_version();
        try { return Marshal.PtrToStringUTF8(ptr) ?? string.Empty; }
        finally { aim_sdk_free_string(ptr); }
    }

    public void OnEvent(Action<string>? handler)
    {
        _eventHandler = handler;
        if (handler is null)
        {
            _eventCallback = null;
            aim_sdk_set_event_callback(null!, IntPtr.Zero);
            return;
        }
        _eventCallback = (json, _) =>
        {
            try { handler(Marshal.PtrToStringUTF8(json) ?? string.Empty); }
            catch { /* never throw across the C boundary */ }
        };
        aim_sdk_set_event_callback(_eventCallback, IntPtr.Zero);
    }

    public int Init(string configJson, string operationId = "aim-init")
        => aim_sdk_init(configJson, operationId);

    public void Uninit(string operationId = "aim-uninit")
        => aim_sdk_uninit(operationId);

    public int Call(string method, string argsJson = "[]", string operationId = "aim-call",
        Action<int, string, string>? callback = null)
    {
        if (callback is null) return CallSync(method, argsJson, operationId).Code;
        var state = new CallState(callback);
        var handle = GCHandle.Alloc(state);
        state.Handle = handle;
        state.Callback = state.OnResult;
        Pending[GCHandle.ToIntPtr(handle)] = state;
        return aim_sdk_call(method, argsJson, operationId,
            state.Callback, GCHandle.ToIntPtr(handle));
    }

    public CallResult CallSync(string method, string argsJson = "[]",
        string operationId = "aim-call", int timeoutMs = 30000)
    {
        var state = new CallState(null);
        var handle = GCHandle.Alloc(state);
        state.Handle = handle;
        state.Callback = state.OnResult;
        Pending[GCHandle.ToIntPtr(handle)] = state;
        var rc = aim_sdk_call(method, argsJson, operationId,
            state.Callback, GCHandle.ToIntPtr(handle));
        if (rc != 0)
        {
            Pending.TryRemove(GCHandle.ToIntPtr(handle), out _);
            handle.Free();
            return new CallResult(rc, string.Empty, $"local error {rc}");
        }
        if (!state.Done.Wait(timeoutMs))
        {
            // Keep the handle alive: a late native callback would otherwise dereference freed memory.
            return new CallResult(-1, string.Empty, $"timeout after {timeoutMs}ms");
        }
        return new CallResult(state.Code, state.Data, state.ErrMsg);
    }

    public int Login(string userId, string token, string operationId = "aim-login",
        Action<int, string, string>? callback = null)
    {
        var state = new CallState(callback);
        var handle = GCHandle.Alloc(state);
        state.Handle = handle;
        state.Callback = state.OnResult;
        Pending[GCHandle.ToIntPtr(handle)] = state;
        return aim_sdk_login(userId, token, operationId,
            state.Callback, GCHandle.ToIntPtr(handle));
    }

    public int Logout(string operationId = "aim-logout", Action<int, string, string>? callback = null)
    {
        var state = new CallState(callback);
        var handle = GCHandle.Alloc(state);
        state.Handle = handle;
        state.Callback = state.OnResult;
        Pending[GCHandle.ToIntPtr(handle)] = state;
        return aim_sdk_logout(operationId, state.Callback, GCHandle.ToIntPtr(handle));
    }

    public int LoginStatus(string operationId = "aim-status")
        => aim_sdk_get_login_status(operationId);

    public string LoginUserId()
    {
        var ptr = aim_sdk_get_login_user_id();
        try { return Marshal.PtrToStringUTF8(ptr) ?? string.Empty; }
        finally { if (ptr != IntPtr.Zero) aim_sdk_free_string(ptr); }
    }

    public void Dispose() => OnEvent(null);

    public readonly record struct CallResult(int Code, string Data, string ErrMsg);

    private sealed class CallState
    {
        private readonly Action<int, string, string>? _callback;
        public readonly ManualResetEventSlim Done = new();
        public GCHandle Handle;
        public ResultCallback Callback = null!;
        public int Code;
        public string Data = string.Empty;
        public string ErrMsg = string.Empty;

        public CallState(Action<int, string, string>? callback) => _callback = callback;

        public void OnResult(int code, IntPtr data, IntPtr errMsg, IntPtr userData)
        {
            Code = code;
            Data = Marshal.PtrToStringUTF8(data) ?? string.Empty;
            ErrMsg = Marshal.PtrToStringUTF8(errMsg) ?? string.Empty;
            _callback?.Invoke(code, Data, ErrMsg);
            Done.Set();
            if (Pending.TryRemove(userData, out _) && Handle.IsAllocated)
            {
                Handle.Free();
            }
        }
    }
}
