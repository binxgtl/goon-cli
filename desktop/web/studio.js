'use strict';
const $=id=>document.getElementById(id), make=(tag,cls,txt)=>{const n=document.createElement(tag);if(cls)n.className=cls;if(txt!==undefined)n.textContent=txt;return n};
const icon=(name)=>{const n=document.createElementNS('http://www.w3.org/2000/svg','svg'),u=document.createElementNS(n.namespaceURI,'use');u.setAttribute('href','#i-'+name);n.setAttribute('aria-hidden','true');n.append(u);return n};
const titles={overview:'Tổng quan dự án',entry:'Tìm điểm bắt đầu',tests:'Tìm kiểm thử'}, commands={overview:'/tong-quan',entry:'/diem-vao',tests:'/kiem-thu'};
let key=location.hash.substring(1), state=null, sessions=[], active=null, turn=null, follow=true, connected=false, modalThen=null;
const palette=$('command-palette'), paletteQuery=$('palette-query'), paletteResults=$('palette-results');
const paletteTriggers=Array.from(document.querySelectorAll('[data-action="open-palette"]'));
const localActions=Array.from(document.querySelectorAll('.card[data-action]'));
let paletteReturn=null, paletteItems=[], paletteIndex=-1;
try{if(key){sessionStorage.setItem('goon-studio-key',key);history.replaceState(null,'',location.pathname)}else key=sessionStorage.getItem('goon-studio-key')||'';const t=localStorage.getItem('goon-studio-theme');if(t==='dark')document.documentElement.dataset.theme='dark'}catch(_){}
function status(s){$('status').textContent=s}
function apiHeaders(){return {'Authorization':'Bearer '+key,'Content-Type':'application/json'}}
async function api(path,data={},signal){const r=await fetch('/api/'+path,{method:'POST',headers:apiHeaders(),body:JSON.stringify(data),credentials:'omit',cache:'no-store',signal});if(!r.ok){let m;try{m=(await r.json()).error}catch(_){}throw Error(m||'Không kết nối được với Studio.')};return r}
async function current(connection=false){state=await (await api(connection?'connection':'state')).json();connected=true;header();return state}
function header(){$('folderName').textContent=state?.project?.name||'Chọn thư mục';$('workspace').title=state?.project?.path||'Chọn thư mục cục bộ';$('version').textContent=state?'v'+state.version:'';$('modeName').textContent=active?.mode==='live'?'API · '+active.engine.model:'Ngoại tuyến';$('mode').title=active?.mode==='live'?active.engine.endpoint:'Chế độ ngoại tuyến';$('prompt').placeholder=active?.mode==='live'?'Hỏi về mã nguồn trong thư mục đã chọn…':'Chọn lối tắt, hoặc nhập / để xem lệnh…';$('mode').disabled=!!turn||!connected;$('newSession').disabled=!!turn||!connected;$('workspace').disabled=!!turn||!connected;$('send').disabled=!connected;$('prompt').disabled=!connected;for(const b of paletteTriggers)b.disabled=!connected;if(palette?.open)renderPalette()}
function navOpen(v){$('rail').classList.toggle('open',v);$('scrim').hidden=!v;$('menu').setAttribute('aria-expanded',String(v));if(v)$('newSession').focus()}
function newChat(){if(turn||!connected)return;if(active)active.draft=$('prompt').value;const s={id:crypto.randomUUID(),name:'Phiên mới',mode:'local',engine:null,project:state?.project?.path||'',messages:[],draft:''};if(sessions.length>=64){status('Đã đạt giới hạn 64 phiên. Lưu bản chép rồi mở lại Studio.');return}sessions.unshift(s);active=s;$('prompt').value='';render();status('Sẵn sàng · Chế độ ngoại tuyến không gọi API.');navOpen(false);$('prompt').focus()}
function updateNav(){const n=$('sessions');n.replaceChildren();for(const s of sessions){const b=make('button','session-item');b.disabled=!!turn;b.setAttribute('aria-current',String(s===active));b.title=s.name;b.append(icon('chat'),make('span','',s.name));b.onclick=()=>switchChat(s);n.append(b)}$('sessionCount').textContent=String(sessions.length).padStart(2,'0')}
async function switchChat(s){if(turn)return;try{if(s.project&&s.project!==state.project.path){state=await(await api('workspace',{path:s.project})).json()}if(active)active.draft=$('prompt').value;active=s;$('prompt').value=s.draft||'';follow=true;render();navOpen(false);$('prompt').focus()}catch(e){status(e.message)}}
function inline(node,str){const rg=/(\x60[^\x60\n]+\x60|\*\*[^*\n]+\*\*)/g;let pos=0;for(const m of str.matchAll(rg)){node.append(document.createTextNode(str.slice(pos,m.index)));const code=m[0][0]==='\x60',len=code?1:2;node.append(make(code?'code':'strong','',m[0].slice(len,-len)));pos=m.index+m[0].length}node.append(document.createTextNode(str.slice(pos)))}
function markdown(text){const box=document.createDocumentFragment();let code=null,list=null;for(const raw of text.split('\n')){if(raw.startsWith('\x60\x60\x60')){list=null;if(code){code=null}else{const p=make('pre');code=make('code');p.append(code);box.append(p)}continue}if(code){code.append(document.createTextNode(raw+'\n'));continue}if(/^[-*] /.test(raw)){if(!list){list=make('ul');box.append(list)}const item=make('li');inline(item,raw.slice(2));list.append(item);continue}list=null;if(!raw.trim())continue;const h=/^#{1,3}\s+/.exec(raw),n=make(h?'h3':'p');inline(n,h?raw.slice(h[0].length):raw);box.append(n)}return box}
async function copy(txt,button){try{await navigator.clipboard.writeText(txt);button.lastChild.textContent='Đã sao chép'}catch(_){status('Không sao chép được. Bạn có thể chọn văn bản hoặc lưu bản chép .txt.')}}
function showMsg(m){const el=make('article','message '+m.role),label=make('div','msg-meta');if(m.role!=='user'){const img=make('img');img.src='/mark.svg';img.alt='';label.append(img)}label.append(make('span','',m.role==='user'?'BẠN':m.mode==='live'?'GOON / API':'GOON / LOCAL'));const body=make('div','msg-body');if(m.role==='user')body.textContent=m.text;else if(m.pending)body.append(make('p','pending',m.text||'Đang xử lý…'));else{if(m.text)body.append(markdown(m.text));if(m.error)body.append(make('p','error',m.error))}el.append(label,body);if(m.role!=='user'&&!m.pending&&m.text){const b=make('button','copy');b.append(icon('copy'),make('span','','Sao chép'));b.onclick=()=>copy(m.text,b);el.append(b)}return el}
function scrollEnd(){if(follow){const el=$('scroller');el.scrollTop=el.scrollHeight}}
function render(){updateNav();header();const t=$('thread');t.replaceChildren(...(active?.messages||[]).map(showMsg));const any=!!active?.messages.length;$('welcome').hidden=any;$('sessionTools').hidden=!any;scrollEnd()}
function showLast(){const t=$('thread'),old=t.lastElementChild;if(old)old.replaceWith(showMsg(active.messages.at(-1)));scrollEnd()}
function resetDialog(){const d=$('dialogBody');d.replaceChildren();return d}
function openDialog(){if(!$('dialog').open)$('dialog').showModal()}
function closeDialog(){modalThen=null;$('dialog').close()}
function actionBtn(txt,cb,secondary=false){const b=make('button','btn'+(secondary?' secondary':''),txt);b.type='button';b.onclick=cb;return b}
function heading(d,title,desc){d.append(make('h2','',title),make('p','',desc))}
function exitDialog(){const d=resetDialog();heading(d,'Thoát Goon Studio?','Nội dung các phiên trong cửa sổ sẽ mất. Lưu bản chép .txt trước nếu bạn cần xem lại.');const actions=make('div','dialog-actions');actions.append(actionBtn('Thoát Studio',async()=>{turn?.abort();try{await api('quit')}catch(e){closeDialog();status(e.message||'Chưa xác nhận đã thoát.');return}closeDialog();connected=false;turn=null;header();document.querySelectorAll('button').forEach(b=>b.disabled=true);status('Đã thoát. Bạn có thể đóng cửa sổ này.')}),actionBtn('Ở lại',closeDialog,true));d.append(actions);openDialog()}
function workDialog(next=null){if(turn)return;const d=resetDialog();modalThen=next;heading(d,'Mở thư mục dự án','Chọn một thư mục trên máy đang chạy Goon Studio. Mở thư mục không gửi dữ liệu tới API.');const l=make('label','','Đường dẫn tuyệt đối');l.htmlFor='folderInput';const i=make('input');i.id='folderInput';i.autocomplete='off';i.value=state?.project?.path||'';i.placeholder=navigator.platform.toLowerCase().includes('win')?'C:\\Projects\\my-app':'/home/ban/projects/my-app';const buttons=make('div','dialog-actions'),err=make('p','dialog-error');err.setAttribute('role','alert');
 async function save(pick){try{buttons.querySelectorAll('button').forEach(b=>b.disabled=true);const old=state.project.path;const result=await(await api(pick?'pick':'workspace',pick?{}:{path:i.value.trim()})).json();if(!result.project.path){return}state=result;if(active.messages.length&&active.project!==state.project.path)newChat();else {active.project=state.project.path;if(old!==state.project.path){active.mode='local';active.engine=null}}header();const cb=modalThen;closeDialog();status('Thư mục: '+state.project.name);if(cb)cb();else $('prompt').focus()}catch(e){err.textContent=e.message}finally{buttons.querySelectorAll('button').forEach(b=>b.disabled=false)}}
 buttons.append(actionBtn('Mở thư mục',()=>save(false)));if(state.picker)buttons.append(actionBtn('Duyệt thư mục…',()=>save(true),true));i.onkeydown=e=>{if(e.key==='Enter'){e.preventDefault();save(false)}};d.append(l,i,buttons,err);openDialog();i.focus();i.select()}
function details(parent,rows){const dl=make('dl','detail');for(const [k,v]of rows)dl.append(make('dt','',k),make('dd','',v));parent.append(dl)}
async function modeDialog(){if(turn)return;try{await current(true)}catch(e){status(e.message);return}const d=resetDialog();heading(d,'Chế độ làm việc','Ngoại tuyến chỉ xem tên mục. Chế độ API dùng CLI đã cấu hình trên máy.');details(d,[['Thư mục',state.project.path||'Chưa chọn'],['CLI',state.engine.hasCLI?'Đã tìm thấy':'Chưa có tệp goon đi kèm'],['Đích API',state.engine.endpoint||'Chưa cấu hình'],['Model',state.engine.model||'Chưa cấu hình'],['GOON_API_KEY',state.engine.hasKey?'Đã đặt trước khi mở Studio':'Chưa đặt khi mở Studio']]);const consent=make('p');consent.append(make('strong','','Khi gửi qua API: '),document.createTextNode('câu hỏi, tối đa 6 lượt API trước trong phiên này, đường dẫn thư mục và nội dung tệp mà CLI đọc trong thư mục đã chọn có thể được gửi tới nhà cung cấp hiển thị ở trên. Nhà cung cấp có thể tính phí. Studio không sửa dự án. Bản ghi CLI tạm được dọn khi lượt chạy kết thúc.'));d.append(consent);
 if(!state.engine.hasCLI||!state.engine.configured||!state.engine.hasKey){const p=make('p');p.append('Đặt ',make('code','','goon.exe'),' cạnh ứng dụng (Linux/macOS: ',make('code','','goon'),'). Trong terminal, dùng ',make('code','','goon setup'),' để chọn URL và model. Mở lại Studio từ terminal đã đặt GOON_API_KEY. Chế độ này không dùng key đã lưu bằng goon setup; không nhập key vào cuộc hội thoại.');d.append(p)}
 const buttons=make('div','dialog-actions'),goLive=actionBtn('Dùng API chỉ đọc',()=>{if(!state.project.path){workDialog(()=>modeDialog());return}if(active.messages.length&&active.engine&&active.engine.receipt!==state.engine.receipt)newChat();active.mode='live';active.engine={...state.engine};active.project=state.project.path;closeDialog();header();status('API: '+active.engine.endpoint+' · '+active.engine.model);$('prompt').focus()});goLive.disabled=!state.engine.hasCLI||!state.engine.configured||!state.engine.hasKey;buttons.append(goLive,actionBtn('Dùng ngoại tuyến',()=>{active.mode='local';closeDialog();header();status('Ngoại tuyến · Không gọi AI hoặc API.');$('prompt').focus()},true));d.append(buttons);openDialog()}
function actionsDialog(initial='/'){if(palette){openPalette(initial,$('prompt'));return}const d=resetDialog();heading(d,'Lệnh ngoại tuyến','Ba tác vụ dưới đây chạy trên máy và không cần API key.');for(const a of Object.keys(titles)){const b=make('button','inline-action');b.append(make('span','',titles[a]),make('code','',commands[a]));b.onclick=()=>{closeDialog();startTurn(a)};d.append(b)}const more=make('div','dialog-actions');more.append(actionBtn('Hỏi AI qua API…',modeDialog,true));d.append(more);openDialog()}
let redraw=0;
async function startTurn(action=''){
 if(turn||!state||!active)return;
 if(!action&&$('prompt').value.trim()==='/'){actionsDialog();return}
 const raw=$('prompt').value.trim();if(!action&&active.mode==='local'){action=Object.keys(commands).find(a=>commands[a]===raw.toLowerCase())||'';if(!action){actionsDialog(raw.startsWith('/')?raw:'/');return}}
 const mode=action?'local':'live',s=active;if(!action&&!raw){$('prompt').focus();return}if(!state.project.path){workDialog(()=>startTurn(action));return}if(mode==='live'&&!s.engine){modeDialog();return}
 if(new TextEncoder().encode(raw).length>16000&&!action){status('Lời nhắn vượt quá 16 KB. Hãy chia ngắn câu hỏi.');return}
 const prompt=action?titles[action]:raw,ctl=new AbortController();turn=ctl;follow=true;if(!action||raw==='/'||commands[action]===raw)$('prompt').value='';s.project=state.project.path;s.messages.push({role:'user',text:prompt});if(s.messages.length===1)s.name=prompt.slice(0,44);const msg={role:'assistant',mode,text:'',pending:true};s.messages.push(msg);render();$('sendIcon').setAttribute('href','#i-stop');$('send').setAttribute('aria-label','Dừng phản hồi');status(mode==='live'?'Đang chờ '+s.engine.endpoint+'…':'Đang xem tên tệp cục bộ…');let ended=false;
 try{const response=await api('run',{session:s.id,mode,action,prompt:action?'':prompt,workspace:s.project,endpoint:mode==='live'?s.engine.endpoint:'',model:mode==='live'?s.engine.model:'',receipt:mode==='live'?s.engine.receipt:''},ctl.signal);
 const reader=response.body.getReader(),decoder=new TextDecoder();let buf='',received=0;
 function event(line){if(!line.trim())return;const e=JSON.parse(line);if(e.type==='delta'){msg.text+=e.text||'';if(!redraw)redraw=requestAnimationFrame(()=>{redraw=0;showLast()})}if(e.type==='error'){ended=true;msg.error=e.text||'Không hoàn tất.'}if(e.type==='done'){ended=true;if(e.text)msg.text=e.text}}
 while(true){const {value,done}=await reader.read();if(done){buf+=decoder.decode();if(buf)event(buf);break}received+=value.length;if(received>10*1024*1024)throw Error('Phản hồi vượt giới hạn.');buf+=decoder.decode(value,{stream:true});let i;while((i=buf.indexOf('\n'))>=0){event(buf.slice(0,i));buf=buf.slice(i+1)}}
 if(!ended)throw Error('Luồng phản hồi bị ngắt hoặc hết thời gian. Hãy thử lại.');status(msg.error?'Lượt chưa hoàn tất.':'Hoàn tất · '+(mode==='local'?'Chỉ xử lý cục bộ.':s.engine.endpoint))
 }catch(e){msg.error=ctl.signal.aborted?'Đã dừng theo yêu cầu.':e.message||'Không kết nối được với Studio.';status(msg.error)}
 finally{if(redraw){cancelAnimationFrame(redraw);redraw=0}ctl.abort();turn=null;msg.pending=false;$('sendIcon').setAttribute('href','#i-up');$('send').setAttribute('aria-label','Gửi tin nhắn');render();if(!palette?.open&&!$('dialog').open)$('prompt').focus()}}
$('composer').onsubmit=e=>{e.preventDefault();if(turn)turn.abort();else startTurn()};$('prompt').onkeydown=e=>{if(e.key==='Enter'&&!e.shiftKey&&!e.isComposing&&e.keyCode!==229){e.preventDefault();if(!turn)startTurn()}};
$('dialogClose').onclick=closeDialog;$('dialog').addEventListener('close',()=>{modalThen=null});$('dialog').onclick=e=>{if(e.target===$('dialog'))closeDialog()};$('newSession').onclick=newChat;$('settings').onclick=modeDialog;$('mode').onclick=modeDialog;$('workspace').onclick=()=>workDialog();$('menu').onclick=()=>navOpen(true);$('scrim').onclick=()=>navOpen(false);
$('theme').onclick=()=>{const dark=document.documentElement.dataset.theme!=='dark';document.documentElement.dataset.theme=dark?'dark':'light';try{localStorage.setItem('goon-studio-theme',dark?'dark':'light')}catch(_){}};
$('scroller').addEventListener('scroll',()=>{const e=$('scroller');follow=e.scrollHeight-e.scrollTop-e.clientHeight<64});$('toBottom').onclick=()=>{follow=true;scrollEnd()};$('export').onclick=()=>{if(!active.messages.length)return;const txt=active.messages.map(m=>(m.role==='user'?'Bạn':'Goon')+':\n'+[m.text,m.error].filter(Boolean).join('\n')).join('\n\n');const u=URL.createObjectURL(new Blob([txt],{type:'text/plain;charset=utf-8'})),a=make('a');a.href=u;a.download='goon-studio-'+active.id.slice(0,8)+'.txt';a.click();setTimeout(()=>URL.revokeObjectURL(u),1500)};
localActions.forEach(b=>b.onclick=()=>startTurn(b.dataset.action));
document.addEventListener('keydown',e=>{
 if(e.isComposing||e.keyCode===229||$('dialog').open)return;
 if((e.ctrlKey||e.metaKey)&&!e.altKey&&!e.shiftKey&&e.key.toLowerCase()==='k'){
  e.preventDefault();
  if(!e.repeat){if(palette?.open)closePalette();else if(palette)openPalette();else newChat()}
  return;
 }
 if(palette?.open)return;
 if(e.altKey&&!e.ctrlKey&&!e.metaKey&&!e.shiftKey&&e.code==='KeyN'){
  e.preventDefault();
  if(!e.repeat)newChat();
 }
 if(e.key==='Escape')navOpen(false);
});
async function boot(){try{if(!key)throw Error('Mở lại Goon Studio từ tệp ứng dụng để kết nối.');await current();newChat();setInterval(()=>{if(!document.hidden&&!turn)current().catch(()=>status('Mất kết nối. Hãy mở lại Goon Studio.'))},60000)}catch(e){connected=false;header();status(e.message);$('settings').disabled=true;localActions.forEach(b=>b.disabled=true)}}
$('exit').onclick=exitDialog;

const searchKey=text=>text.normalize('NFD').replace(/\p{M}/gu,'').toLowerCase().replace(/đ/g,'d');
function paletteCommands(){
 const entries=[];
 const add=(id,name,detail,mark,aliases,run)=>entries.push({id,name,detail,mark,aliases,run});
 if(turn)add('stop','Dừng phản hồi','Kết thúc lượt đang chạy','stop','stop cancel huy',()=>turn?.abort());
 else {
  if(sessions.length<64)add('new','Phiên mới','Bắt đầu một cuộc trò chuyện trống','plus','new session chat',newChat);
  add('folder','Mở thư mục dự án','Chọn thư mục trên máy','folder','workspace open folder du an',()=>workDialog());
  const localIcons={overview:'grid',entry:'route',tests:'check'};
  const localAliases={overview:'overview summary tree',entry:'entry readme start',tests:'test kiểm thử tests'};
  for(const id of Object.keys(titles))add(id,titles[id],commands[id]+' · Ngoại tuyến',localIcons[id],localAliases[id],()=>startTurn(id));
 }
 add('theme','Đổi giao diện','Chuyển sáng / tối','sun','theme dark light',()=>{$('theme').click()});
 if(active?.messages.length){
  add('export','Lưu bản chép .txt','Tải nội dung phiên về máy','download','export transcript save',()=>{$('export').click()});
  add('bottom','Đến tin mới','Cuộn tới cuối phiên','arrow','latest bottom scroll',()=>{$('toBottom').click()});
 }
 if(!turn)for(const s of sessions){
  if(s===active)continue;
  add('session-'+s.id,s.name,'Chuyển sang phiên trong cửa sổ','chat','session phien chuyen switch '+(s.project.split(/[\\/]/).filter(Boolean).at(-1)||''),()=>switchChat(s));
 }
 return entries;
}
function syncPaletteSelection(index,scroll=false){
 paletteIndex=index;
 const current=paletteResults.children[index];
 for(const [i,option] of Array.from(paletteResults.children).entries()){
  option.setAttribute('aria-selected',String(i===index));
  option.classList.toggle('is-active',i===index);
 }
 if(current){
  paletteQuery.setAttribute('aria-activedescendant',current.id);
  if(scroll)current.scrollIntoView({block:'nearest'});
 }else paletteQuery.removeAttribute('aria-activedescendant');
}
function renderPalette(reset=false){
 const prev=reset?null:paletteItems[paletteIndex]?.id;
 const q=searchKey(paletteQuery.value.trim());
 const words=q.split(/\s+/).filter(Boolean);
 paletteItems=paletteCommands().map(entry=>{
  const name=searchKey(entry.name), detail=searchKey(entry.detail), aliases=searchKey(entry.aliases);
  const target=[name,detail,aliases].join(' ');
  const matched=q.startsWith('/')?detail.startsWith(q):words.every(word=>target.includes(word));
  const rank=!q?0:q===name||q===detail.split(' · ')[0]?0:name.startsWith(q)||detail.startsWith(q)?1:name.includes(q)?2:3;
  return matched?{...entry,rank}:null;
 }).filter(Boolean).sort((a,b)=>a.rank-b.rank);
 paletteResults.replaceChildren(...paletteItems.map((entry,i)=>{
  const el=make('li','palette-option');
  el.id='palette-option-'+entry.id;
  el.setAttribute('role','option');
  const copy=make('span','palette-option-copy');
  copy.append(make('span','palette-option-title',entry.name),make('span','palette-option-detail',entry.detail));
  el.append(icon(entry.mark),copy);
  el.addEventListener('mousedown',e=>e.preventDefault()); // keep focus/active descendant on the combobox
  el.addEventListener('click',()=>runPalette(i));
  return el;
 }));
 $('palette-empty').hidden=paletteItems.length>0;
 const previous=prev?paletteItems.findIndex(entry=>entry.id===prev):-1;
 syncPaletteSelection(paletteItems.length?Math.max(0,previous):-1);
 if(reset)paletteResults.scrollTop=0;
}
function openPalette(initial='',invoker=document.activeElement){
 if(!connected||$('dialog').open||!palette||palette.open)return;
 paletteReturn=invoker;
 paletteQuery.value=initial;
 renderPalette(true);
 paletteQuery.setAttribute('aria-expanded','true');
 palette.showModal();
 paletteQuery.focus();
}
function closePalette(){
 if(!palette?.open)return;
 palette.close();
 paletteQuery.setAttribute('aria-expanded','false');
 const returnTo=paletteReturn;
 paletteReturn=null;
 if(returnTo instanceof HTMLElement&&returnTo.isConnected&&!returnTo.matches(':disabled'))returnTo.focus();
 if(document.activeElement!==returnTo)$('prompt').focus();
}
function runPalette(index){
 const entry=paletteItems[index];
 if(!entry||!connected)return;
 // A turn or session change may have invalidated the item since it was drawn.
 const current=paletteCommands().find(cmd=>cmd.id===entry.id);
 if(!current){renderPalette();return}
 closePalette();
 current.run();
}
if(palette){
 paletteQuery.setAttribute('role','combobox');
 paletteQuery.setAttribute('aria-autocomplete','list');
 paletteQuery.setAttribute('aria-expanded','false');
 paletteQuery.setAttribute('aria-controls',paletteResults.id);
 paletteResults.setAttribute('role','listbox');
 paletteQuery.addEventListener('input',()=>renderPalette(true));
 paletteQuery.addEventListener('keydown',e=>{
  if(e.isComposing||e.keyCode===229)return;
  if(e.key==='ArrowDown'||e.key==='ArrowUp'){
   e.preventDefault();
   if(paletteItems.length)syncPaletteSelection((paletteIndex+(e.key==='ArrowDown'?1:-1)+paletteItems.length)%paletteItems.length,true);
  }else if(e.key==='Enter'){
   e.preventDefault();
   runPalette(paletteIndex);
  }
 });
 palette.addEventListener('keydown',e=>{
  if(e.key!=='Escape')return;
  e.stopPropagation();
  if(e.isComposing||e.keyCode===229)return;
  e.preventDefault();
  closePalette();
 });
 palette.addEventListener('cancel',e=>{e.preventDefault();closePalette()});
 palette.addEventListener('click',e=>{if(e.target===palette||e.target.closest('[data-action="close-palette"]'))closePalette()});
 for(const button of paletteTriggers)button.addEventListener('click',()=>openPalette('',button));
}

header();
boot();
