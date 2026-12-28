# Third-party notices

SmartIoT is licensed under AGPL-3.0-or-later (see [LICENSE](LICENSE)). It includes the components below, each under its own license. The release packages contain the full license texts in `THIRD-PARTY-LICENSES.txt`; in a source build they are in the Go module cache and in `web/node_modules`.

## Program

| Component | License |
|---|---|
| Go standard library, golang.org/x/{crypto, image, net, sync, sys, text} | BSD-3-Clause |
| gorm.io/gorm, gorm.io/driver/postgres, github.com/jinzhu/{inflection, now} | MIT |
| github.com/jackc/{pgx, pgpassfile, pgservicefile, puddle} | MIT |
| github.com/glebarez/sqlite | MIT |
| github.com/glebarez/go-sqlite, modernc.org/{sqlite, libc, mathutil, memory} (SQLite itself is in the public domain) | BSD-3-Clause |
| github.com/remyoudompheng/bigfft | BSD-3-Clause |
| github.com/mochi-mqtt/server, github.com/rs/xid | MIT |
| github.com/gorilla/websocket | BSD-2-Clause |
| github.com/dop251/goja, github.com/dlclark/regexp2 | MIT |
| github.com/go-sourcemap/sourcemap | BSD-2-Clause |
| github.com/google/pprof | Apache-2.0 |
| github.com/google/uuid | BSD-3-Clause |
| github.com/xuri/{excelize, efp, nfp} | BSD-3-Clause |
| github.com/richardlehane/{mscfb, msoleps} | Apache-2.0 |
| github.com/tiendc/go-deepcopy | MIT |
| go.bug.st/serial | BSD-3-Clause |
| github.com/shirou/gopsutil, github.com/tklauser/go-sysconf | BSD-3-Clause |
| github.com/tklauser/numcpus, github.com/ebitengine/purego | Apache-2.0 |
| github.com/go-ole/go-ole, github.com/yusufpapurcu/wmi | MIT |
| github.com/kardianos/service | Zlib |
| github.com/robfig/cron, github.com/dustin/go-humanize, github.com/mattn/go-isatty | MIT |
| gopkg.in/yaml.v3 | MIT and Apache-2.0 |

## Web pages

| Component | License |
|---|---|
| Vue, Vue Router | MIT |
| Element Plus, @element-plus/icons-vue | MIT |
| Apache ECharts | Apache-2.0 |
| zrender | BSD-3-Clause |
| CodeMirror | MIT |
| Barlow, Barlow Semi Condensed (fonts) | OFL-1.1 |

## Used only for tests and examples

github.com/eclipse/paho.mqtt.golang (EPL-2.0 or EDL-1.0) in the tests, paho-mqtt (EPL-2.0 or EDL-1.0) in the Raspberry Pi example, ArduinoJson and PubSubClient (MIT) in the Arduino example.
