#pragma once
#include <ArduinoJson.h>
#include <stdint.h>
#include <string.h>

// The test switch is virtual. Store the previous result so a redelivery never
// executes a command twice, including when the first execution was rejected.
struct Board {
  struct Answer {
    char no[65];
    bool ok;
  } replies[12] = {};
  uint8_t slot = 0;
  bool value = false;

  const Answer *receive(bool property, const uint8_t *bytes, size_t n) {
    if (!n || n > 2048) return nullptr;
    JsonDocument d;
    if (deserializeJson(d, bytes, n)) return nullptr;
    const char *no = d["no"];
    if (!no || !*no || strlen(no) >= sizeof(Answer::no)) return nullptr;
    for (const auto &prev : replies) {
      if (!strcmp(prev.no, no)) return &prev;
    }
    Answer &ans = replies[slot];
    slot = (slot + 1) % (sizeof(replies) / sizeof(replies[0]));
    strcpy(ans.no, no);
    const auto props = d["props"].as<JsonObjectConst>();
    ans.ok = property && d["kind"] == "property" && props.size() == 1 && props["sw"].is<bool>();
    if (ans.ok) value = props["sw"].as<bool>();
    return &ans;
  }
};
