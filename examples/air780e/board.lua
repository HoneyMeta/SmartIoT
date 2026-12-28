-- The switch is deliberately virtual so this example cannot energize physical outputs.
local board = {}

local function valid(s)
    return type(s) == "string" and #s > 0 and #s <= 64 and s:match("^[%w_.:-]+$")
end

function board.open(c)
    if not valid(c.product) or not valid(c.device) or type(c.host) ~= "string" or #c.host == 0
        or type(c.secret) ~= "string" or #c.secret == 0 then return end
    local ssl = false
    if c.lab ~= true then
        local ca = io.readFile("/luadb/server_ca.crt")
        if not ca or #ca == 0 or not mqtt.VERIFY_REQUIRED then return end
        ssl = {server_cert = ca, verify = mqtt.VERIFY_REQUIRED}
    end
    local port = tonumber(c.port) or (ssl and 8883 or 1883)
    if port < 1 or port > 65535 or port % 1 ~= 0 then return end
    local client = mqtt.create(socket.LWIP_GP, c.host, port, ssl)
    if not client then return end
    client:auth(c.device, c.product .. "/" .. c.device, c.secret, true)
    client:keepalive(60)
    client:autoreconn(true, 5000)

    local root = "iot/" .. c.product .. "/" .. c.device .. "/"
    local value, seen, order = false, {}, {}
    local function send(kind, data)
        client:publish(root .. "up/" .. kind, json.encode(data), 1, 0)
    end
    local function report()
        if client:ready() then
            send("property", {sw = value, uptime = math.floor(mcu.ticks() / 1000)})
        end
    end
    local function receive(topic, payload)
        if topic ~= root .. "down/property" and topic ~= root .. "down/service" then return end
        if type(payload) ~= "string" or #payload > 2048 then return end
        local ok, data = pcall(json.decode, payload)
        if not ok or type(data) ~= "table" or not valid(data.no) then return end
        local no = data.no
        if not seen[no] then
            local props, keys = data.props, 0
            if type(props) == "table" then for _ in pairs(props) do keys = keys + 1 end end
            local reply = {no = no, ok = false, msg = "unsupported command"}
            if topic == root .. "down/property" and data.kind == "property" and keys == 1
                and type(props.sw) == "boolean" then
                value = props.sw
                reply = {no = no, ok = true}
            end
            table.insert(order, no)
            seen[no] = reply
            if #order > 16 then seen[table.remove(order, 1)] = nil end
        end
        send("reply", seen[no])
        if seen[no].ok then report() end
    end
    client:on(function(_, event, data, payload, meta)
        if event == "conack" then
            client:subscribe(root .. "down/#", 1)
            send("info", {info = {version = VERSION, board = "Air780E"}})
            report()
        elseif event == "recv" and not (meta and (meta.retain == 1 or meta.retain == true)) then
            receive(data, payload)
        end
    end)
    client:connect()
    return {report = report}
end

return board
