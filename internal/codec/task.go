package codec

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/des"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"hash"
	"io"
	"strings"
)

// cryptoHelpers are the digests and ciphers that device and platform protocols ask for.
func cryptoHelpers(set func(string, any), must func(any) []byte, arr func([]byte) []any) {
	sum := func(h hash.Hash, v any) string { h.Write(must(v)); return hex.EncodeToString(h.Sum(nil)) }
	set("md5", func(v any) string { return sum(md5.New(), v) })
	set("sha1", func(v any) string { return sum(sha1.New(), v) })
	set("sha256", func(v any) string { return sum(sha256.New(), v) })
	set("hmacMd5", func(k, v any) string { return sum(hmac.New(md5.New, must(k)), v) })
	set("hmacSha1", func(k, v any) string { return sum(hmac.New(sha1.New, must(k)), v) })
	set("hmacSha256", func(k, v any) string { return sum(hmac.New(sha256.New, must(k)), v) })
	// encrypt("aes-cbc", key, data, iv): aes-ecb, aes-cbc, aes-ctr, des-ecb, des-cbc, des3-ecb, des3-cbc; PKCS#7 padding for ecb and cbc.
	set("encrypt", func(mode string, key, data, iv any) ([]any, error) {
		b, err := crypt(mode, must(key), must(data), must(iv), true)
		return arr(b), err
	})
	set("decrypt", func(mode string, key, data, iv any) ([]any, error) {
		b, err := crypt(mode, must(key), must(data), must(iv), false)
		return arr(b), err
	})
}

func crypt(mode string, key, data, iv []byte, enc bool) ([]byte, error) {
	alg, chain, _ := strings.Cut(strings.ToLower(mode), "-")
	var b cipher.Block
	var err error
	switch alg {
	case "aes":
		b, err = aes.NewCipher(key)
	case "des":
		b, err = des.NewCipher(key)
	case "des3":
		if len(key) == 16 {
			key = append(key[:16:16], key[:8]...)
		}
		b, err = des.NewTripleDESCipher(key)
	default:
		return nil, errors.New("不认识的算法：" + mode)
	}
	if err != nil {
		return nil, err
	}
	n := b.BlockSize()
	if chain != "ecb" {
		if len(iv) == 0 {
			iv = make([]byte, n)
		}
		if len(iv) != n {
			return nil, fmt.Errorf("初始向量要 %d 字节", n)
		}
	}
	if chain == "ctr" {
		out := make([]byte, len(data))
		cipher.NewCTR(b, iv).XORKeyStream(out, data)
		return out, nil
	}
	if enc {
		p := n - len(data)%n
		data = append(data[:len(data):len(data)], bytes.Repeat([]byte{byte(p)}, p)...)
	} else if len(data) == 0 || len(data)%n != 0 {
		return nil, fmt.Errorf("密文长度要是 %d 的整数倍", n)
	}
	out := make([]byte, len(data))
	switch {
	case chain == "cbc" && enc:
		cipher.NewCBCEncrypter(b, iv).CryptBlocks(out, data)
	case chain == "cbc":
		cipher.NewCBCDecrypter(b, iv).CryptBlocks(out, data)
	case chain == "ecb":
		for i := 0; i < len(data); i += n {
			if enc {
				b.Encrypt(out[i:], data[i:])
			} else {
				b.Decrypt(out[i:], data[i:])
			}
		}
	default:
		return nil, errors.New("不认识的模式：" + mode)
	}
	if !enc { // devices often pad with zeros, so other padding is left alone
		if p := int(out[len(out)-1]); p > 0 && p <= n && bytes.Equal(out[len(out)-p:], bytes.Repeat([]byte{byte(p)}, p)) {
			out = out[:len(out)-p]
		}
	}
	return out, nil
}

// XML turns a document into nested objects: text of leaves, arrays for repeated elements, attributes as "@name".
func XML(s string) (any, error) {
	d := xml.NewDecoder(strings.NewReader(s))
	d.Strict = false
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	var read func(xml.StartElement, int) (any, error)
	read = func(at xml.StartElement, depth int) (any, error) {
		if depth > 64 {
			return nil, errors.New("XML 层数太多")
		}
		m, text := map[string]any{}, ""
		for _, a := range at.Attr {
			m["@"+a.Name.Local] = a.Value
		}
		for {
			t, err := d.Token()
			if err != nil {
				return nil, err
			}
			switch x := t.(type) {
			case xml.CharData:
				text += string(x)
			case xml.EndElement:
				if text = strings.TrimSpace(text); len(m) == 0 {
					return text, nil
				}
				if text != "" {
					m["#text"] = text
				}
				return m, nil
			case xml.StartElement:
				v, err := read(x, depth+1)
				if err != nil {
					return nil, err
				}
				k := x.Name.Local
				if old, ok := m[k]; !ok {
					m[k] = v
				} else if l, ok := old.([]any); ok {
					m[k] = append(l, v)
				} else {
					m[k] = []any{old, v}
				}
			}
		}
	}
	for {
		t, err := d.Token()
		if err != nil {
			return nil, errors.New("不是 XML：" + err.Error())
		}
		if x, ok := t.(xml.StartElement); ok {
			v, err := read(x, 0)
			return map[string]any{x.Name.Local: v}, err
		}
	}
}
