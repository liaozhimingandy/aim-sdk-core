package aim.sdk;
public class Test {
    public static void main(String[] args) throws Exception {
        AimSdk sdk = new AimSdk();
        System.out.println("version=" + sdk.version());
        AimSdk.CallResult r = sdk.callSync("GetSdkVersion", "[]", "op-java", 30000);
        System.out.println("sync code=" + r.code() + " data=" + r.data() + " err=" + r.errMsg());
        if (r.code() != 0 || !"v0.1.0".equals(r.data())) System.exit(1);
        AimSdk.CallResult u = sdk.callSync("NoSuchMethod", "[]", "op-java", 30000);
        System.out.println("unknown code=" + u.code() + " err=" + u.errMsg());
        if (u.code() == 0) System.exit(2);
        System.out.println("Java ABI smoke PASS");
    }
}
