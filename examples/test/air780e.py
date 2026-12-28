"""Execute the unmodified LuatOS example in a Lua VM with simulated platform APIs."""
import json
from pathlib import Path
from secrets import token_hex
from lupa.lua54 import LuaRuntime

lua = LuaRuntime(unpack_returned_tuples=True)
root = Path(__file__).resolve().parents[1] / 'air780e'
events = []
def to_dict(t):
    return {k: to_dict(v) if hasattr(v, 'items') else v for k, v in t.items()}

def publish(topic, body, qos, retain):
    assert qos == 1 and retain == 0
    events.append((topic, json.loads(body)))

env = lua.globals()
env.test_cfg = lua.table_from(dict(host='iot.local', product='demo_board', device='CELL-1', secret=token_hex()))
env.encode = lambda obj: json.dumps(to_dict(obj))
env.decode = lambda raw: lua.table_from(json.loads(raw), recursive=True)
env.sent = publish
lua.execute("""
json = {encode=encode, decode=decode}
package.preload.sys = function()
    return {taskInit=function(f) task=f end, run=function() end, wait=function() coroutine.yield() end}
end
fskv={init=function() return true end, get=function() return test_cfg end}
socket={LWIP_GP=1,adapter=function() return true end}
mcu={ticks=function() return 4000 end}
io.readFile=function(path) return 'ca' end
subscriptions = 0
local connected = false
local mock = {
    auth=function(_,id,user,key,clean) assert(id == test_cfg.device and user == "demo_board/CELL-1" and key == test_cfg.secret and clean) end,
    on=function(_,f) callback=f end, keepalive=function(_,n) assert(n == 60) end,
    subscribe=function(_,topic,qos) assert(topic == 'iot/demo_board/CELL-1/down/#' and qos == 1) subscriptions=subscriptions+1 end,
    autoreconn=function(_,auto,ms) assert(auto and ms == 5000) end,
    ready=function() return connected end,
    connect=function() connected=true end,
    publish=function(_,t,b,q,r) sent(t,b,q,r) end
}
mqtt = {VERIFY_REQUIRED=2,create=function(_,h,p,s)
    assert(h == test_cfg.host and p == 8883 and s.verify == mqtt.VERIFY_REQUIRED)
    return mock
end}
function signal(event,topic,body,retain)
    if event == "conack" then connected=true end
    if event == "disconnect" then connected=false end
    callback(mock,event,topic,body,{retain=retain})
end
""")
env.package.loaded.board = lua.execute((root / 'board.lua').read_text())
lua.execute((root / 'main.lua').read_text())
lua.execute("tick=coroutine.wrap(task); tick()")
env.signal('conack')
prefix = 'iot/demo_board/CELL-1/'
assert events[0][0] == prefix + 'up/info'
assert events[1] == (prefix + 'up/property', {'sw':False, 'uptime':4})
def send(no, value, retain=False):
    env.signal('recv', prefix+'down/property', json.dumps({'no':no,'kind':'property','props':{'sw':value}}), retain)
send('1', True)
assert events[-2] == (prefix+'up/reply', {'no':'1','ok':True})
send('1', False)
assert events[-1][1]['sw'] is True
send('2', 'false')
assert events[-1][1]['ok'] is False
count = len(events)
send('3', False, True)
env.signal('recv', prefix+'down/property', '[]')
env.signal('disconnect')
env.tick()
assert len(events) == count
env.signal('conack')
assert env.subscriptions == 2 and events[-1][1]['sw'] is True
send('4', False)
assert events[-1][1]['sw'] is False
print("air780e: Lua startup, subscription, report, reply, duplicate, rejection, disconnect and reconnect passed")
