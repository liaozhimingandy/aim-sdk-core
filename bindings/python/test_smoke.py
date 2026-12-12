import os
import sys
import threading

sys.path.insert(0, os.path.dirname(__file__))
from aim_sdk import AimSdk

sdk = AimSdk(os.environ.get("AIM_SDK_LIBRARY"))
assert sdk.version() == "v0.1.0", sdk.version()

rc, data, err = sdk.call_sync("GetSdkVersion")
assert rc == 0 and data == "v0.1.0" and err == "", (rc, data, err)

rc, data, err = sdk.call_sync("NoSuchMethod")
assert rc != 0 and err, (rc, data, err)

login_done = threading.Event()
login_result = []
sdk.login("u", "t", "op-python", lambda code, d, e: (login_result.append((code, e)), login_done.set()))
assert login_done.wait(3), "login callback timeout"
assert login_result and login_result[0][0] != 0, login_result

print("Python C ABI smoke PASS")
