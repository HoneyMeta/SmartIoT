// Host check for the same ArduinoJson parser used on all three boards.
#include "Board.h"
#include <cassert>

int main() {
  Board board;
  auto command = [&](const char *text) {
    return board.receive(true, reinterpret_cast<const uint8_t *>(text), strlen(text));
  };
  const auto *result = command(R"({"no":"a","kind":"property","props":{"sw":true}})");
  assert(result && result->ok && board.value && !strcmp(result->no, "a"));
  assert(command(R"({"no":"a","kind":"property","props":{"sw":false}})") == result && board.value);
  assert(!command("[]"));
  assert(!command("{"));
  assert(!command(R"({"no":"b","kind":"property","props":{"sw":"true"}})")->ok);
  assert(!command(R"({"no":"c","kind":"property","props":{"sw":false,"x":1}})")->ok && board.value);
  assert(command(R"({"no":"d","kind":"property","props":{"sw":false}})")->ok && !board.value);
}
