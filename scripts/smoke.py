#!/usr/bin/env python3
"""Exercise the real HTTP stack; requires a running Compose deployment."""
import json, os, time, urllib.request, urllib.error, http.cookiejar
base=os.getenv('GATEWAY_URL','http://localhost:8080')
key=os.environ['GATEWAY_API_KEY']; admin=os.environ['ADMIN_API_KEY']
def call(path, body=None, key=key, cache=False):
    headers={'Authorization':'Bearer '+key,'Content-Type':'application/json'}
    if cache: headers['X-Switchboard-Cache']='true'
    req=urllib.request.Request(base+path,data=json.dumps(body).encode() if body else None,headers=headers)
    return urllib.request.urlopen(req,timeout=35)
assert call('/readyz').status==200
assert call('/v1/models').status==200
body={'model':'switchboard','messages':[{'role':'user','content':'smoke-'+str(time.time_ns())}]}
with call('/v1/chat/completions',body,cache=True) as r:
    assert r.status==200 and r.headers['X-Switchboard-Cache']=='MISS'; assert json.load(r)['choices']
    if os.getenv('EXPECT_PROVIDER'): assert r.headers['X-Switchboard-Provider']==os.environ['EXPECT_PROVIDER']
with call('/v1/chat/completions',body,cache=True) as r:
    assert r.headers['X-Switchboard-Cache']=='HIT'
with call('/v1/chat/completions',{**body,'stream':True}) as r:
    assert r.headers['Content-Type']=='text/event-stream'; assert b'data: [DONE]' in r.read()
try: call('/admin/overview')
except urllib.error.HTTPError as e: assert e.code==401
else: raise AssertionError('Application key must not read analytics')
for _ in range(20):
    with call('/admin/overview',key=admin) as r: stats=json.load(r)
    if stats['summary']['requests']>=3: break
    time.sleep(.25)
else: raise AssertionError('Analytics were not persisted')
assert stats['summary']['saved']>0
print('PASS: readiness, models, completion, cache, SSE, key separation, persisted analytics')

# Check the dashboard's server-side authentication and proxy boundary.
dashboard=os.getenv('DASHBOARD_URL','http://localhost:3000')
jar=http.cookiejar.CookieJar(); client=urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
def dash(path, body=None, origin=dashboard):
    req=urllib.request.Request(dashboard+path, data=json.dumps(body).encode() if body is not None else None, headers={'Content-Type':'application/json','Origin':origin})
    return client.open(req,timeout=40)
try: dash('/api/overview')
except urllib.error.HTTPError as e: assert e.code==401
else: raise AssertionError('Dashboard telemetry exposed without session')
try: dash('/api/session',{'password':os.environ['DASHBOARD_PASSWORD']},origin='https://untrusted.invalid')
except urllib.error.HTTPError as e: assert e.code==403
else: raise AssertionError('Cross-origin login accepted')
with dash('/api/session',{'password':os.environ['DASHBOARD_PASSWORD']}) as r: assert r.status==200
assert any(c.name=='switchboard_session' for c in jar)
with dash('/api/overview') as r: assert 'summary' in json.load(r)
with dash('/api/chat',{**body,'stream':True}) as r: assert b'data: [DONE]' in r.read()
print('PASS: dashboard session, origin checks, authenticated telemetry, SSE proxy')
