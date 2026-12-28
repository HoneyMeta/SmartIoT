// SmartIoT MQTT example for Arduino UNO R4 WiFi, ESP8266 and ESP32.
// Feed one JSON object over USB serial after boot. No credential is compiled in or echoed.
#include <Arduino.h>
#if defined(ARDUINO_ARCH_ESP8266)
#include <ESP8266WiFi.h>
#include <WiFiClientSecure.h>
#include <time.h>
static BearSSL::WiFiClientSecure secureLink;
#elif defined(ARDUINO_ARCH_ESP32)
#include <WiFi.h>
#include <WiFiClientSecure.h>
#include <time.h>
static WiFiClientSecure secureLink;
#elif defined(ARDUINO_ARCH_RENESAS_UNO) || defined(ARDUINO_UNOR4_WIFI) || defined(ARDUINO_ARCH_RENESAS)
#include <WiFiS3.h>
static WiFiSSLClient secureLink;
#else
#error Choose ESP32, ESP8266 or UNO R4 WiFi
#endif
#include <PubSubClient.h>
#include "Board.h"

static Board board;
static WiFiClient labLink;
static PubSubClient broker;
static JsonDocument conf;
static String user, prefix;
static bool configured, lab;
static unsigned long nextTry, nextReport, backoff = 1000;

static bool sendJson(const char *kind, JsonDocument &doc) {
  char text[384];
  if (measureJson(doc) >= sizeof text) return false;
  serializeJson(doc, text, sizeof text);
  return broker.publish((prefix + "up/" + kind).c_str(), text);
}

static void report() {
  JsonDocument p;
  p["sw"] = board.value;
  p["uptime"] = millis() / 1000UL;
  sendJson("property", p);
  nextReport = millis() + 30000;
}

static void receive(char *topic, uint8_t *bytes, unsigned int n) {
  const bool property = prefix + "down/property" == topic;
  if (!property && prefix + "down/service" != topic) return;
  const auto *answer = board.receive(property, bytes, n);
  if (!answer) return;
  JsonDocument reply;
  reply["no"] = answer->no;
  reply["ok"] = answer->ok;
  if (!answer->ok) reply["msg"] = "unsupported command";
  sendJson("reply", reply);
  if (answer->ok) report();
}

static bool identifier(const char *s) {
  if (!s || !*s || strlen(s) > 64) return false;
  for (; *s; ++s) if (!isalnum((unsigned char)*s) && !strchr("_.:-", *s)) return false;
  return true;
}

static bool configure() {
  if (deserializeJson(conf, Serial)) return false;
  const char *product = conf["product"], *device = conf["device"];
  if (!identifier(product) || !identifier(device)) return false;
  for (const char *key : {"host", "secret", "ssid"}) {
    const char *value = conf[key];
    if (!value || !*value) return false;
  }
  lab = conf["lab"].is<bool>() && conf["lab"].as<bool>();
  if (!conf["port"].isNull() && (!conf["port"].is<uint16_t>() || conf["port"].as<uint16_t>() == 0)) return false;
  const uint16_t port = conf["port"] | (lab ? 1883 : 8883);
  user = String(product) + "/" + device;
  prefix = "iot/" + user + "/";
  if (!broker.setBufferSize(2304)) return false;
  if (lab) broker.setClient(labLink);
  else {
#if defined(ARDUINO_ARCH_ESP32) || defined(ARDUINO_ARCH_ESP8266)
    const char *ca = conf["ca"];
    if (!ca || !strstr(ca, "BEGIN CERTIFICATE")) return false;
#if defined(ARDUINO_ARCH_ESP8266)
    static BearSSL::X509List anchors(ca);
    secureLink.setTrustAnchors(&anchors);
#else
    secureLink.setCACert(ca);
#endif
#endif
    broker.setClient(secureLink);
  }
  const char *host = conf["host"];
  broker.setServer(host, port).setCallback(receive).setKeepAlive(60).setSocketTimeout(8);
#if defined(ARDUINO_ARCH_ESP32) || defined(ARDUINO_ARCH_ESP8266)
  WiFi.persistent(false);
  WiFi.mode(WIFI_STA);
#endif
  return true;
}

static void connectBoard() {
  if (WiFi.status() != WL_CONNECTED) {
    const char *ssid = conf["ssid"];
    const char *wifi = conf["wifi"] | "";
    if (*wifi) WiFi.begin(ssid, wifi); else WiFi.begin(ssid);
    // Give association and DHCP time to finish before attempting another join.
    if (backoff < 10000) backoff = 10000;
    return;
  }
#if defined(ARDUINO_ARCH_ESP32) || defined(ARDUINO_ARCH_ESP8266)
  if (!lab && time(nullptr) < 1700000000) {
    configTime(0, 0, conf["ntp"] | "pool.ntp.org");
    return;
  }
#endif
  const char *device = conf["device"], *credential = conf["secret"];
  if (!broker.connect(device, user.c_str(), credential)) return;
  if (!broker.subscribe((prefix + "down/#").c_str(), 1)) {
    broker.disconnect();
    return;
  }
  JsonDocument info;
  info["info"]["version"] = "1.0.0";
  info["info"]["board"] = "Arduino";
  sendJson("info", info);
  report();
  backoff = 1000;
  Serial.println("SmartIoT connected.");
}

void setup() {
  Serial.begin(115200);
  Serial.setTimeout(5000);
  Serial.println("Waiting for private setup over USB.");
}

void loop() {
  if (!configured) {
    if (Serial.available() > 0) {
      if (isspace(Serial.peek())) Serial.read();
      else {
        configured = configure();
        if (!configured) {
          conf.clear();
          while (Serial.available() > 0) Serial.read();
          Serial.println("Invalid setup. Check the fields and retry.");
        }
      }
    }
    delay(20);
    return;
  }
  if (broker.connected() && broker.loop()) {
    if ((int32_t)(millis() - nextReport) >= 0) report();
  } else if ((int32_t)(millis() - nextTry) >= 0) {
    connectBoard();
    nextTry = millis() + backoff;
    if (backoff < 60000) backoff = backoff > 30000 ? 60000 : backoff * 2;
  }
  delay(10);
}
