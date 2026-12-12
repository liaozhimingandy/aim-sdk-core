using System;

using Aim.Sdk;

var sdk = new AimSdk();
Console.WriteLine("version=" + sdk.Version());
var result = sdk.CallSync("GetSdkVersion");
Console.WriteLine($"sync code={result.Code} data={result.Data} err={result.ErrMsg}");
if (result.Code != 0 || result.Data != "v0.1.0") Environment.Exit(1);
var unknown = sdk.CallSync("NoSuchMethod");
Console.WriteLine($"unknown code={unknown.Code} err={unknown.ErrMsg}");
if (unknown.Code == 0) Environment.Exit(2);
Console.WriteLine("C# ABI smoke PASS");
