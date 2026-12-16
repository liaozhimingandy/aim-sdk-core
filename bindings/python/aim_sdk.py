"""ctypes wrapper for the AIM SDK C ABI.

Usage:
    from aim_sdk import AimSdk
    sdk = AimSdk()                    # or AimSdk("/path/to/libaim_sdk.so")
    sdk.on_event(lambda e: print(e))
    sdk.init(config_dict)
    code, data, err = sdk.call_sync("GetSdkVersion")
"""

from __future__ import annotations

import ctypes
import json
import os
import platform
import threading
from typing import Any, Callable, Optional

EventCallback = Callable[[dict], None]
ResultCallback = Callable[[int, str, str], None]


def _default_library_name() -> str:
    system = platform.system()
    if system == "Windows":
        return "aim_sdk.dll"
    if system == "Darwin":
        return "libaim_sdk.dylib"
    return "libaim_sdk.so"


class AimSdk:
    _EVENT = ctypes.CFUNCTYPE(None, ctypes.c_char_p, ctypes.c_void_p)
    _RESULT = ctypes.CFUNCTYPE(None, ctypes.c_int, ctypes.c_char_p,
                               ctypes.c_char_p, ctypes.c_void_p)

    def __init__(self, library_path: Optional[str] = None):
        path = library_path or os.environ.get("AIM_SDK_LIBRARY") or _default_library_name()
        self._lib = ctypes.CDLL(path)
        self._bind()
        self._event_handler: Optional[EventCallback] = None
        self._event_cb = None
        self._pending: dict[int, tuple[Optional[ResultCallback], Optional[threading.Event], Any]] = {}
        self._lock = threading.Lock()
        self._next_token = 1

    def _bind(self) -> None:
        lib = self._lib
        lib.aim_sdk_version.argtypes = []
        lib.aim_sdk_version.restype = ctypes.c_void_p
        lib.aim_sdk_free_string.argtypes = [ctypes.c_void_p]
        lib.aim_sdk_free_string.restype = None
        lib.aim_sdk_set_event_callback.argtypes = [self._EVENT, ctypes.c_void_p]
        lib.aim_sdk_set_event_callback.restype = None
        lib.aim_sdk_init.argtypes = [ctypes.c_char_p, ctypes.c_char_p]
        lib.aim_sdk_init.restype = ctypes.c_int
        lib.aim_sdk_uninit.argtypes = [ctypes.c_char_p]
        lib.aim_sdk_uninit.restype = None
        lib.aim_sdk_login.argtypes = [ctypes.c_char_p, ctypes.c_char_p,
                                      ctypes.c_char_p, self._RESULT, ctypes.c_void_p]
        lib.aim_sdk_login.restype = ctypes.c_int
        lib.aim_sdk_logout.argtypes = [ctypes.c_char_p, self._RESULT, ctypes.c_void_p]
        lib.aim_sdk_logout.restype = ctypes.c_int
        lib.aim_sdk_call.argtypes = [ctypes.c_char_p, ctypes.c_char_p,
                                     ctypes.c_char_p, self._RESULT, ctypes.c_void_p]
        lib.aim_sdk_call.restype = ctypes.c_int
        lib.aim_sdk_get_login_status.argtypes = [ctypes.c_char_p]
        lib.aim_sdk_get_login_status.restype = ctypes.c_int
        lib.aim_sdk_get_login_user_id.argtypes = []
        lib.aim_sdk_get_login_user_id.restype = ctypes.c_void_p

    def version(self) -> str:
        ptr = self._lib.aim_sdk_version()
        try:
            return ctypes.string_at(ptr).decode("utf-8")
        finally:
            self._lib.aim_sdk_free_string(ptr)

    def on_event(self, handler: Optional[EventCallback]) -> None:
        self._event_handler = handler
        if handler is None:
            self._event_cb = None
            self._lib.aim_sdk_set_event_callback(self._EVENT(), None)
            return

        @self._EVENT
        def callback(raw: bytes, _user_data: int) -> None:
            try:
                payload = json.loads(raw.decode("utf-8"))
                handler(payload)
            except Exception:
                # Never let a host-language exception cross the C boundary.
                pass

        self._event_cb = callback
        self._lib.aim_sdk_set_event_callback(callback, None)

    def init(self, config: Any, operation_id: str = "aim-init") -> int:
        if not isinstance(config, str):
            config = json.dumps(config, ensure_ascii=False)
        return self._lib.aim_sdk_init(config.encode(), operation_id.encode())

    def uninit(self, operation_id: str = "aim-uninit") -> None:
        self._lib.aim_sdk_uninit(operation_id.encode())

    def _dispatch(self, token: int, code: int, data: str, err: str) -> None:
        with self._lock:
            callback, waiter, _holder = self._pending.pop(token, (None, None, None))
        if callback is not None:
            callback(code, data, err)
        if waiter is not None:
            waiter._result = (code, data, err)  # type: ignore[attr-defined]
            waiter.set()

    def _register(self, callback: Optional[ResultCallback],
                  waiter: Optional[threading.Event]) -> tuple[int, Any]:
        with self._lock:
            token = self._next_token
            self._next_token += 1

        @self._RESULT
        def bridge(code: int, data: bytes, err: bytes, user_data: int) -> None:
            self._dispatch(int(user_data or 0), code,
                           data.decode("utf-8") if data else "",
                           err.decode("utf-8") if err else "")

        self._pending[token] = (callback, waiter, bridge)
        return token, bridge

    def call(self, method: str, args: Any = None, operation_id: str = "aim-call",
             callback: Optional[ResultCallback] = None) -> int:
        if args is None:
            args_json = "[]"
        elif isinstance(args, str):
            args_json = args
        else:
            args_json = json.dumps(args, ensure_ascii=False)

        token, _bridge = self._register(callback, None)
        return self._lib.aim_sdk_call(method.encode(), args_json.encode(),
                                      operation_id.encode(), _bridge,
                                      ctypes.c_void_p(token))

    def call_sync(self, method: str, args: Any = None,
                  operation_id: str = "aim-call", timeout: float = 30.0) -> tuple[int, str, str]:
        waiter = threading.Event()
        token, _bridge = self._register(None, waiter)
        if args is None:
            args_json = "[]"
        elif isinstance(args, str):
            args_json = args
        else:
            args_json = json.dumps(args, ensure_ascii=False)
        rc = self._lib.aim_sdk_call(method.encode(), args_json.encode(),
                                    operation_id.encode(), _bridge,
                                    ctypes.c_void_p(token))
        if rc != 0:
            with self._lock:
                self._pending.pop(token, None)
            return rc, "", f"local error {rc}"
        if not waiter.wait(timeout):
            with self._lock:
                self._pending.pop(token, None)
            return -1, "", f"timeout after {timeout}s"
        return getattr(waiter, "_result")

    def login(self, user_id: str, token: str, operation_id: str = "aim-login",
              callback: Optional[ResultCallback] = None) -> int:
        token_id, _bridge = self._register(callback, None)
        return self._lib.aim_sdk_login(user_id.encode(), token.encode(),
                                       operation_id.encode(), _bridge,
                                       ctypes.c_void_p(token_id))

    def logout(self, operation_id: str = "aim-logout",
               callback: Optional[ResultCallback] = None) -> int:
        token_id, _bridge = self._register(callback, None)
        return self._lib.aim_sdk_logout(operation_id.encode(), _bridge,
                                        ctypes.c_void_p(token_id))

    def login_status(self, operation_id: str = "aim-status") -> int:
        return self._lib.aim_sdk_get_login_status(operation_id.encode())

    def login_user_id(self) -> str:
        ptr = self._lib.aim_sdk_get_login_user_id()
        try:
            return ctypes.string_at(ptr).decode("utf-8") if ptr else ""
        finally:
            if ptr:
                self._lib.aim_sdk_free_string(ptr)
