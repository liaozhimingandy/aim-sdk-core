import 'package:aim_sdk_flutter/aim_sdk_flutter.dart';
import 'package:flutter/material.dart';

void main() => runApp(const AimExampleApp());

class AimExampleApp extends StatelessWidget {
  const AimExampleApp({super.key});

  @override
  Widget build(BuildContext context) => MaterialApp(
        title: 'AIM Flutter 示例',
        home: const LoginPage(),
      );
}

class LoginPage extends StatefulWidget {
  const LoginPage({super.key});

  @override
  State<LoginPage> createState() => _LoginPageState();
}

class _LoginPageState extends State<LoginPage> with WidgetsBindingObserver {
  AimClient? _client;
  AimLiveKitMedia? _media;
  final _user = TextEditingController(text: 'p7c_user_m');
  final _token = TextEditingController();
  final _peer = TextEditingController(text: 'p7c_user_n');
  final _text = TextEditingController(text: 'hello from flutter');
  final _log = <String>[];

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.paused) {
      _media?.onAppPaused();
    } else if (state == AppLifecycleState.resumed) {
      _media?.onAppResumed();
    }
  }

  void _append(Object line) => setState(() => _log.insert(0, line.toString()));

  Future<void> _connect() async {
    final client = await AimClient.create(const AimConfig(
      apiUrl: 'http://10.0.2.2:10002',
      wsUrl: 'ws://10.0.2.2:10001',
      systemType: 'FlutterExample',
    ));
    _media = AimLiveKitMedia();
    client.setMediaEngine(_media);
    client.events.listen((e) => _append('event ${e.type} ${e.key}'));
    final identity = await client.login(userID: _user.text, token: _token.text);
    setState(() => _client = client);
    _append('login ${identity.userID}');
  }

  Future<void> _send() async {
    final msg = await _client!.im.sendText(recvID: _peer.text, text: _text.text);
    _append('sent ${msg.clientMsgID} seq=${msg.seq}');
  }

  Future<void> _close() async {
    await _client?.close();
    setState(() => _client = null);
    _append('closed');
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(title: const Text('AIM Flutter 示例')),
        body: Padding(
          padding: const EdgeInsets.all(16),
          child: Column(
            children: [
              TextField(controller: _user, decoration: const InputDecoration(labelText: '用户')),
              TextField(controller: _token, decoration: const InputDecoration(labelText: 'Token')),
              TextField(controller: _peer, decoration: const InputDecoration(labelText: '发给')),
              TextField(controller: _text, decoration: const InputDecoration(labelText: '内容')),
              Wrap(spacing: 8, children: [
                ElevatedButton(onPressed: _connect, child: const Text('登录')),
                ElevatedButton(onPressed: _send, child: const Text('发送')),
                OutlinedButton(onPressed: _close, child: const Text('关闭')),
              ]),
              const SizedBox(height: 12),
              Expanded(child: ListView(children: _log.map(Text.new).toList())),
            ],
          ),
        ),
      );

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _client?.close();
    super.dispose();
  }
}
