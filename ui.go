package main

const uiHTML = `<!doctype html><html><head><meta charset="utf-8">
<title>Cyberman Command Center</title><meta name="viewport" content="width=device-width,initial-scale=1">
<style>
:root{--bg:#0b0f14;--card:#141b24;--edge:#2c3a48;--teal:#2ce8d5;--silver:#cdd6e0;--muted:#8291a0}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--silver);font:15px -apple-system,Helvetica,Arial,sans-serif;padding:24px}
h1{margin:0;font-size:28px}.sub{color:var(--muted);margin:4px 0 20px}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(320px,1fr));gap:16px}
.card{background:var(--card);border:1px solid var(--edge);border-radius:16px;padding:18px}
.card h2{margin:0 0 10px;font-size:14px;letter-spacing:2px;color:var(--teal)}
button{background:transparent;color:var(--teal);border:1px solid var(--teal);border-radius:10px;padding:8px 14px;margin:3px;cursor:pointer;font-size:14px}
button:hover{background:rgba(44,232,213,.12)}
input{background:#0b0f14;color:var(--silver);border:1px solid var(--edge);border-radius:10px;padding:9px;width:100%;margin:4px 0}
.muted{color:var(--muted)}.ok{color:var(--teal)}.bad{color:#ff9d7a}
pre{white-space:pre-wrap;word-break:break-word;font:13px ui-monospace,Menlo,monospace;color:var(--muted)}
.clip{border-top:1px solid var(--edge);padding:8px 0;font-size:14px}
</style></head><body>
<h1>Command Center</h1><div class="sub">Phone · Watch · Lights · Mac — one place</div>
<div class="grid">
 <div class="card"><h2>PHONE</h2><div id="phone" class="muted">Checking…</div>
  <button onclick="act('/api/ring')">Ring</button><button onclick="phonePhoto(false)">Rear photo</button><button onclick="phonePhoto(true)">Front photo</button>
  <button onclick="act('/api/battery')">Battery</button><div id="photoOut"></div></div>
 <div class="card"><h2>LIGHTS</h2><div id="lights" class="muted">Checking…</div>
  <button onclick="lights('on')">On</button><button onclick="lights('off')">Off</button>
  <button onclick="lights('movie')">Movie</button><button onclick="lights('night')">Night</button>
  <button onclick="lights('focus')">Focus</button><button onclick="lights('sunrise')">Sunrise</button>
  <button onclick="lights('party')">Party</button></div>
 <div class="card"><h2>TEXTS</h2><div id="texts" class="muted">Read latest texts from the phone.</div>
  <button onclick="readTexts()">Read texts</button>
  <input id="textTo" placeholder="Name or number"><input id="textMsg" placeholder="Message">
  <button onclick="sendText()">Send text…</button></div>
 <div class="card"><h2>MUSIC</h2><div class="muted">Phone playback</div>
  <button onclick="music('playpause')">Play/Pause</button><button onclick="music('next')">Skip</button>
  <button onclick="music('volumeUp')">Vol +</button><button onclick="music('volumeDown')">Vol −</button>
  <input id="artist" placeholder="Play artist… e.g. Bob Dylan">
  <button onclick="playArtist()">Play artist</button></div>
 <div class="card"><h2>CLIPBOARD</h2><div id="macclip" class="muted">Mac clipboard not fetched yet.</div>
  <button onclick="fetchMacClip()">Fetch Mac clipboard</button>
  <input id="clipText" placeholder="Text to put on Mac / send to phone">
  <button onclick="setMacClip()">Set Mac clipboard</button>
  <button onclick="sendPhoneClip()">Send to phone</button>
  <button onclick="fetchPhoneClips()">Fetch phone clips</button>
  <div id="clips"></div></div>
 <div class="card"><h2>SPARK</h2><div class="muted">Ask Spark (via phone relay; reply can take a minute)</div>
  <input id="sparkMsg" placeholder="Message for Spark…">
  <button onclick="askSpark()">Ask Spark</button><pre id="sparkOut"></pre></div>
 <div class="card"><h2>MAC AGENT</h2><div id="mac" class="muted">Checking…</div></div>
 <div class="card"><h2>SETTINGS</h2>
  <input id="phoneHost" placeholder="Phone IP (Moto G on home Wi-Fi)">
  <input id="phoneToken" type="password" placeholder="Phone API token (from CybermanWatch Command Center card)">
  <input id="macToken" type="password" placeholder="CybermanMac agent token">
  <button onclick="saveSettings()">Save settings</button>
  <div id="setMsg" class="muted"></div></div>
</div>
<pre id="log"></pre>
<script>
const $=id=>document.getElementById(id);
function log(m){$('log').textContent=(typeof m==='string'?m:JSON.stringify(m,null,1))+'\n'+$('log').textContent}
async function j(u,o){const r=await fetch(u,o);return r.json()}
async function refresh(){
 const s=await j('/api/ui/status');
 $('phone').innerHTML=s.phone.connected?'<span class="ok">Connected</span><pre>'+JSON.stringify(s.phone.data,null,1)+'</pre>':'<span class="bad">Not connected</span> — '+s.phone.reason;
 $('mac').innerHTML=s.mac.connected?'<span class="ok">Connected</span><pre>'+JSON.stringify(s.mac.data,null,1)+'</pre>':'<span class="bad">Not connected</span> — '+s.mac.reason;
 $('lights').innerHTML=s.lights.connected?'<span class="ok">Connected</span><pre>'+JSON.stringify(s.lights.data,null,1)+'</pre>':'<span class="bad">Not connected</span> — '+s.lights.reason;
 const c=await j('/api/ui/clips');
 $('clips').innerHTML=c.clips.map((e,i)=>'<div class="clip">'+(i+1)+'. ['+e.source+'] '+e.text.slice(0,120).replace(/</g,'&lt;')+'</div>').join('')||'<div class="muted">No clips yet.</div>';
}
async function act(path,body){log(await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path,body:body||{}})}));refresh()}
function lights(a){act('/api/lights',{action:a})}
function music(a){act('/api/music',{action:a})}
function playArtist(){act('/api/music',{action:'playSearch',query:$('artist').value})}
async function phonePhoto(front){$('photoOut').innerHTML='<div class="muted">Taking '+(front?'front':'rear')+' photo…</div>';const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/photo',body:{format:'json',front:!!front}})});if(r.ok&&r.photoBase64){const src='data:image/jpeg;base64,'+r.photoBase64;const name='cyberman-'+(front?'front':'rear')+'-'+new Date().toISOString().replace(/[:.]/g,'-')+'.jpg';$('photoOut').innerHTML='<img alt="Phone photo" style="max-width:100%;border-radius:12px;margin-top:8px" src="'+src+'"><div style="margin-top:8px"><a download="'+name+'" href="'+src+'" style="color:var(--teal);border:1px solid var(--teal);border-radius:10px;padding:8px 14px;text-decoration:none;display:inline-block">Save photo (.jpg)</a></div>'}else{$('photoOut').innerHTML='';log(r)}}
async function readTexts(){const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/texts',body:{limit:5}})});if(r.ok&&r.messages){$('texts').innerHTML=r.messages.map(m=>'<div class="clip"><b>'+String(m.from).replace(/</g,'&lt;')+'</b> <span class="muted">'+String(m.at).replace(/</g,'&lt;')+'</span><br>'+String(m.body).replace(/</g,'&lt;')+'</div>').join('')||'No texts.'}else{log(r)}}
async function fetchPhoneClips(){const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/clips',body:{}})});log(r)}
function sendText(){if(confirm('Send text to '+$('textTo').value+'?'))act('/api/texts/send',{to:$('textTo').value,message:$('textMsg').value,confirmed:true})}
async function askSpark(){$('sparkOut').textContent='Asking Spark…';const r=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/spark',body:{message:$('sparkMsg').value}})});if(!r.ok||!r.id){$('sparkOut').textContent='Error: '+(r.error||'no reply id');return}for(let i=0;i<24;i++){await new Promise(res=>setTimeout(res,5000));const p=await j('/api/ui/phone/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:'/api/spark/reply',body:{id:r.id}})});if(p.ready){$('sparkOut').textContent='Spark: '+p.text;return}$('sparkOut').textContent='Waiting for Spark… ('+((i+1)*5)+'s)'}$('sparkOut').textContent='No reply yet — it may still buzz your watch.'}
async function fetchMacClip(){const r=await j('/api/ui/mac/clipboard');$('macclip').textContent=r.ok?r.text:('Error: '+r.error);refresh()}
async function setMacClip(){log(await j('/api/ui/mac/clipboard',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({text:$('clipText').value})}));refresh()}
function sendPhoneClip(){act('/api/clipboard',{text:$('clipText').value})}
async function saveSettings(){const r=await j('/api/ui/settings',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({phoneHost:$('phoneHost').value,phoneToken:$('phoneToken').value,macToken:$('macToken').value})});$('setMsg').textContent=r.ok?'Saved.':'Error: '+r.error;$('phoneToken').value='';$('macToken').value='';refresh()}
refresh();setInterval(refresh,15000);
</script></body></html>`
