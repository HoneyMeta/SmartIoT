package i18n

import "testing"

func TestText(t *testing.T) {
	for in, want := range map[string]string{
		"设备不在线":           "The device is offline",
		"试运行不下发：1 号泵":     "Not sent in a trial: 1 号泵",
		"超过 5 分钟没有数据":     "No data for more than 5 min",
		"第 2 次，满 5 次才继续":  "No. 2 of 5, ends here",
		"30 秒内满 4 次":      "4 reached within 30 s",
		"1 号泵 在线":         "1 号泵 online",
		"查看设备密钥 PMP-0001": "Saw the device secret of PMP-0001",
		"从站号不对：abc":       "Wrong station number: abc",
		"客户自己写的话":         "客户自己写的话",
		"plain":           "plain",
		"批量生成 20 台设备，产品 温湿度传感器": "Created 20 devices of product 温湿度传感器",
	} {
		if got := Text("en-US", in); got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
		if got := Text("zh-CN", in); got != in {
			t.Errorf("Chinese text changed: %q", got)
		}
	}
	if got := string(JSON("en-US", []byte(`[{"name":"连接超时","n":12345678901234567}]`))); got != `[{"n":12345678901234567,"name":"Connection timed out"}]` {
		t.Error(got)
	}
}

func BenchmarkMiss(b *testing.B) {
	parts.once.Do(prepare)
	for i := 0; i < b.N; i++ {
		look("一号车间二楼的水泵今天早上检修过", 0)
	}
}
