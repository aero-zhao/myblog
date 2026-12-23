(function(){
  "use strict";
  const get=id=>document.getElementById(id);
  const ta=get("edContent"), form=ta.form, fields=form.elements;
  const en=document.documentElement.lang==="en", tr=(zh,eng)=>en?eng:zh;
  const extra=get("edExtra"),wrap=ta.closest(".ed-wrap");
  wrap.querySelector(".ed-tools").after(get("edActions"));
  ta.parentElement.after(get("edOutput"));
  const prefix="myblog.draft.v1."+extra.dataset.owner+".";
  const key=prefix+(fields.id.value||"new"), pending=prefix+"submit";
  const state=get("edState"), restore=get("edLoad"), discard=get("edForget");
  const names=["title","category","created_at","summary","tags","content_format","content"];
  function values(){
    const out={};
    for(const n of names)out[n]=fields[n].value;
    out.published=fields.published.checked;
    return out;
  }
  const initial=JSON.stringify(values());
  let held=null, timer, dirty=false;
  function storageError(){state.textContent=tr("此浏览器无法保存草稿，请手工备份","Browser storage unavailable. Keep a local copy.");}
  function forget(){
    localStorage.removeItem(key);
    held=null;restore.hidden=discard.hidden=true;state.textContent="";
  }
  try{
    const submitted=JSON.parse(sessionStorage.getItem(pending)||"null");
    if(submitted && fields.id.value && (submitted.key===key||submitted.key===prefix+"new")){
      const saved=JSON.parse(localStorage.getItem(submitted.key)||"null");
      if(saved && saved.at===submitted.at && names.every(n=>saved.values[n].trim()===fields[n].value.trim())){
        localStorage.removeItem(submitted.key);
      }
    }
    sessionStorage.removeItem(pending);
    const draft=JSON.parse(localStorage.getItem(key)||"null");
    if(draft && draft.values && names.every(n=>typeof draft.values[n]==="string")){
      if(JSON.stringify(draft.values)===initial){forget();}
      else{
        held=draft;
        restore.hidden=discard.hidden=false;
        state.textContent=tr("发现本机草稿，请先恢复或丢弃 ","Local draft, restore or discard ")+new Date(held.at).toLocaleString();
      }
    }
  }catch(e){storageError();}
  function save(){
    clearTimeout(timer);
    if(held||!dirty)return;
    try{
      const data=values();
      if(JSON.stringify(data)===initial){forget();dirty=false;return;}
      const draft={at:Date.now(),values:data};
      localStorage.setItem(key,JSON.stringify(draft));
      state.textContent=tr("草稿已保存在此浏览器 ","Draft saved locally ")+new Date().toLocaleTimeString();
      discard.hidden=false;
      dirty=false;
    }catch(e){storageError();}
  }
  function changed(){
    dirty=true;clearTimeout(timer);timer=setTimeout(save,650);
  }
  form.addEventListener("input",changed);
  form.addEventListener("change",changed);
  ta.addEventListener("input",changed);
  window.addEventListener("pagehide",save);
  form.addEventListener("submit",()=>{
    if(held)return;
    save();
    try{
      const draft=JSON.parse(localStorage.getItem(key)||"null");
      if(draft)sessionStorage.setItem(pending,JSON.stringify({key:key,at:draft.at}));
    }catch(e){storageError();}
  });
  discard.onclick=()=>{
    if(!confirm(tr("清除此浏览器中的草稿？当前编辑内容会保留。","Remove this local draft? The current editor contents will stay.")))return;
    try{const wasHeld=!!held;forget();dirty=wasHeld&&JSON.stringify(values())!==initial;if(dirty)save();}catch(e){storageError();}
  };
  restore.onclick=()=>{
    if(!held)return;
    if(dirty&&!confirm(tr("恢复草稿将替换当前编辑内容，继续吗？","Replace your edits with this draft?")))return;
    for(const n of names)fields[n].value=held.values[n];
    fields.published.checked=held.values.published;
    held=null;restore.hidden=true;
    fields.content_format.dispatchEvent(new Event("change",{bubbles:true}));
    ta.dispatchEvent(new Event("input",{bubbles:true}));
  };
  const button=get("edPreview"),output=get("edOutput"),hint=get("edHint"),frame=get("edFrame");
  let active=false,delay,controller;
  function preview(){
    clearTimeout(delay);
    if(controller)controller.abort();
    const available=fields.content_format.value==="md";
    button.hidden=!available;
    output.hidden=!available||!active;
    wrap.classList.toggle("ed-previewing",!output.hidden);
    button.setAttribute("aria-pressed",String(!output.hidden));
    if(output.hidden){frame.srcdoc="";return;}
    hint.textContent=tr("正在预览…","Rendering…");
    delay=setTimeout(async()=>{
      controller=new AbortController();
      const signal=controller.signal;
      try{
        const res=await fetch("/admin/post/preview",{method:"POST",body:ta.value,signal:signal,headers:{"Content-Type":"text/plain;charset=UTF-8"}});
        const data=await res.json();
        if(signal.aborted)return;
        if(!res.ok||typeof data.html!=="string")throw new Error(data.error||"HTTP "+res.status);
        frame.srcdoc=`<!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'"><style>body{font:16px/1.7 system-ui,sans-serif;color:#202633;background:#fff;margin:18px;overflow-wrap:anywhere}pre{padding:10px;background:#f2f4f6;overflow:auto}img,video{max-width:100%}table{border-collapse:collapse}td,th{border:1px solid #bec5cc;padding:5px}a{pointer-events:none}</style>`+data.html;
        hint.textContent=tr("Markdown 预览 · 外部媒体不加载","Markdown preview · remote media disabled");
      }catch(e){if(!signal.aborted)hint.textContent=tr("预览失败 ","Preview failed ")+e.message;}
    },320);
  }
  button.onclick=()=>{active=!active;preview();};
  ta.addEventListener("input",preview);
  fields.content_format.addEventListener("change",preview);
  preview();
})();
