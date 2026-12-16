import React, { useEffect, useRef, useState } from "react";
import { AppState, Button, SafeAreaView, ScrollView, Text, TextInput, View } from "react-native";
import { registerGlobals } from "@livekit/react-native";
import { AIMClient, AIMLiveKitMedia } from "@aim-im/sdk-react-native";

registerGlobals();

export default function App() {
  const [api] = useState("http://10.0.2.2:10002");
  const [ws] = useState("ws://10.0.2.2:10001");
  const [user, setUser] = useState("p7c_user_m");
  const [token, setToken] = useState("");
  const [peer, setPeer] = useState("p7c_user_n");
  const [text, setText] = useState("hello from react-native");
  const [log, setLog] = useState<string[]>([]);
  const clientRef = useRef<AIMClient | null>(null);
  const mediaRef = useRef<AIMLiveKitMedia | null>(null);

  	const append = (line: string) => setLog((prev) => [line, ...prev]);

  useEffect(() => {
    const sub = AppState.addEventListener("change", (state) => {
      if (state === "background") void clientRef.current?.media.camera(false);
    });
    return () => {
      sub.remove();
      mediaRef.current?.stop();
      void clientRef.current?.close();
    };
  }, []);

  const connect = async () => {
    const client = await AIMClient.create({ apiUrl: api, wsUrl: ws, systemType: "ReactNativeExample" });
    const media = new AIMLiveKitMedia(client);
    media.start();
    clientRef.current = client;
    mediaRef.current = media;
    client.onAny((event) => append(`event ${event.type} ${event.key}`));
    const identity = await client.login(user, token);
    append(`login ${identity.userID}`);
  };

  return (
    <SafeAreaView>
      <View style={{ padding: 16 }}>
        <TextInput value={user} onChangeText={setUser} placeholder="用户" />
        <TextInput value={token} onChangeText={setToken} placeholder="Token" />
        <TextInput value={peer} onChangeText={setPeer} placeholder="发给" />
        <TextInput value={text} onChangeText={setText} placeholder="内容" />
        <Button title="登录" onPress={() => void connect()} />
        <Button
          title="发送"
          onPress={async () => {
            const msg = await clientRef.current!.im.sendText(peer, text);
            append(`sent ${msg.clientMsgID} seq=${msg.seq}`);
          }}
        />
        <Button
          title="关闭"
          onPress={async () => {
            mediaRef.current?.stop();
            await clientRef.current?.close();
            append("closed");
          }}
        />
        <ScrollView style={{ maxHeight: 320, marginTop: 12 }}>
          {log.map((line, i) => (
            <Text key={i}>{line}</Text>
          ))}
        </ScrollView>
      </View>
    </SafeAreaView>
  );
}
