// uiprobe 是给 Android 客户端 UI 走查造数据的探针：以指定账号登录后，向对端发送文本/语音消息。
//
// 用法：
//
//	AIM_API=http://192.168.0.105:10002 AIM_WS=ws://192.168.0.105:10001 \
//	AIM_USER=aimtest_ui2 AIM_TOKEN=<jwt> AIM_PEER=aimtest_ui1 \
//	AIM_TEXT_COUNT=3 AIM_SOUND=/path/to.wav go run ./e2e/uiprobe
package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"aim/aim-sdk-core/client"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// ensureWav 生成一个 2 秒的 16bit 单声道 PCM 语音样本，供语音消息发送使用。
func ensureWav(dir string) (string, error) {
	path := filepath.Join(dir, "uiprobe-voice.wav")
	const rate = 16000
	seconds := 2
	samples := rate * seconds
	dataLen := samples * 2
	buf := make([]byte, 44+dataLen)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataLen))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], 1)
	binary.LittleEndian.PutUint32(buf[24:28], rate)
	binary.LittleEndian.PutUint32(buf[28:32], rate*2)
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataLen))
	for i := 0; i < samples; i++ {
		t := float64(i) / float64(rate)
		v := int16(6000 * sin(2*3.141592653589793*440*t))
		binary.LittleEndian.PutUint16(buf[44+i*2:], uint16(v))
	}
	return path, os.WriteFile(path, buf, 0o644)
}

func sin(x float64) float64 {
	// 简易泰勒级数，避免额外依赖
	x = x - 2*3.141592653589793*float64(int(x/(2*3.141592653589793)))
	term, sum := x, x
	for i := 1; i < 8; i++ {
		term *= -x * x / float64((2*i)*(2*i+1))
		sum += term
	}
	return sum
}

func main() {
	api := env("AIM_API", "http://192.168.0.105:10002")
	ws := env("AIM_WS", "ws://192.168.0.105:10001")
	user := os.Getenv("AIM_USER")
	token := os.Getenv("AIM_TOKEN")
	peer := os.Getenv("AIM_PEER")
	textCount, _ := strconv.Atoi(env("AIM_TEXT_COUNT", "0"))
	sound := os.Getenv("AIM_SOUND")
	if user == "" || token == "" || peer == "" {
		fmt.Println("AIM_USER / AIM_TOKEN / AIM_PEER required")
		os.Exit(2)
	}
	dataDir := env("AIM_DATA", filepath.Join(os.TempDir(), "aim-uiprobe-"+user))
	_ = os.MkdirAll(dataDir, 0o755)

	c, err := client.NewClient(client.Config{
		SystemType:          "linux",
		PlatformID:          5,
		APIURL:              api,
		WSURL:               ws,
		DataDir:             dataDir,
		LogLevel:            2,
		IsLogStandardOutput: true,
		DeviceID:            "uiprobe-" + user,
	})
	if err != nil {
		fmt.Println("new client error:", err)
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := c.Login(ctx, user, token); err != nil {
		fmt.Println("login error:", err)
		os.Exit(1)
	}
	fmt.Println("login ok:", user)
	time.Sleep(4 * time.Second)

	for i := 1; i <= textCount; i++ {
		msgID, err := c.IM().SendTextMessage(ctx, peer, fmt.Sprintf("UIPROBE 文本消息 #%d 发送时间 %s", i, time.Now().Format("15:04:05")))
		fmt.Printf("send text #%d -> id=%s err=%v\n", i, msgID, err)
		time.Sleep(700 * time.Millisecond)
	}

	if sound != "" {
		if _, statErr := os.Stat(sound); statErr != nil {
			path, werr := ensureWav(dataDir)
			if werr != nil {
				fmt.Println("wav error:", werr)
			} else {
				sound = path
			}
		}
		msgID, err := c.IM().SendMessageDraft(ctx, client.OutgoingMessageDraft{Type: client.OutgoingSound, Path: sound, Duration: 2}, peer, "")
		fmt.Printf("send sound -> id=%s err=%v path=%s\n", msgID, err, sound)
	}

	if err := c.Logout(ctx); err != nil {
		fmt.Println("logout error:", err)
	}
	time.Sleep(500 * time.Millisecond)
	fmt.Println("done")
}
