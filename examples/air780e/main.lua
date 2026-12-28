-- LuatOS / Air780E. Configuration is provisioned by the owner outside of this script.
PROJECT = "smartiot_board"
VERSION = "1.0.0"
sys = require("sys")
local board = require("board")

sys.taskInit(function()
    if not fskv.init() then
        log.error(PROJECT, "configuration storage unavailable")
        return
    end
    local conf = fskv.get("smartiot")
    if type(conf) ~= "table" then
        log.warn(PROJECT, "board not provisioned")
        return
    end
    while not socket.adapter(socket.LWIP_GP) do
        sys.waitUntil("IP_READY", 10000)
    end
    local client = board.open(conf)
    if not client then
        log.error(PROJECT, "check provisioning and CA certificate")
        return
    end
    while true do
        sys.wait(30000)
        client.report()
    end
end)
sys.run()
