import 'package:aim_sdk_flutter/aim_sdk_flutter.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('protocol method table matches Go (89 items)', () {
    expect(aimMethods.length, 89);
    expect(aimMethods.first, 'client.status');
    expect(aimMethods.last, 'rtc.group.mediaState');
    expect(aimMethods.toSet().length, aimMethods.length);
  });

  test('error codes stable', () {
    expect(AimErrorCode.notInitialized, 4002);
    expect(AimErrorCode.notLoggedIn, 4003);
    expect(AimErrorCode.unknownMethod, 4005);
    expect(AimErrorCode.groupCallFull, 1810);
    expect(AimErrorCode.mediaNotConnected, 1821);
  });

  test('config serializes to the Go Config JSON shape', () {
    const config = AimConfig(apiUrl: 'http://127.0.0.1:10002', wsUrl: 'ws://127.0.0.1:10001', deviceID: 'd1');
    final json = config.toJson();
    expect(json['apiUrl'], 'http://127.0.0.1:10002');
    expect(json['engine'], 'remote');
    expect(json['platformID'], 5);
  });
}

