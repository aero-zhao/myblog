package main

// postEditorMediaScript 是正文编辑器的媒体小工具条：
// 选文件 → 传到 /admin/post/upload → 按当前格式往光标处插一段引用；支持拖拽与粘贴截图。
const postEditorMediaScript = `<script>(function(){
var ta=document.getElementById('edContent');if(!ta)return;
var msg=document.getElementById('edMsg'),imgIn=document.getElementById('edPickImg'),vidIn=document.getElementById('edPickVideo');
var api='/admin/post/upload',format=ta.form.elements.content_format,queue=[],focused=false;
var cancel=document.getElementById('edCancel'),retry=document.getElementById('edRetry'),active=null,failed=[];
cancel.onclick=function(){if(active)active.abort();};
retry.onclick=function(){
  var files=failed.splice(0);retry.hidden=true;
  files.forEach(uploadAny);
};
ta.addEventListener('focus',function(){focused=true;});
ta.form.addEventListener('submit',function(e){
  if(queue.length){e.preventDefault();say('媒体正在上传，完成后请再保存文章','err');}
});
function say(t,kind){
  if(!msg)return;
  clearTimeout(say.t);msg.textContent=t;msg.className='ed-msg'+(kind?' '+kind:'');
  if(kind==='ok')say.t=setTimeout(function(){msg.textContent='';msg.className='ed-msg';},4500);
}
function selection(){
  return {value:ta.value,start:focused?ta.selectionStart:ta.value.length,end:focused?ta.selectionEnd:ta.value.length};
}
function insert(text,block,pos){
  pos=pos||selection();
  // 上传期间正文有改动时，避免用过期的选区覆盖用户刚写的内容。
  if(pos.value!==ta.value){pos=selection();pos.end=pos.start;}
  var before=ta.value.slice(0,pos.start),after=ta.value.slice(pos.end);
  if(block){
    if(before&&!/\n\s*$/.test(before))before+='\n\n';else if(before&&!/\n\n$/.test(before))before+='\n';
    if(after&&!/^\s*\n/.test(after))after='\n\n'+after;
  }
  ta.value=before+text+after;
  ta.selectionStart=ta.selectionEnd=(before+text).length;
  ta.focus();ta.dispatchEvent(new Event('input'));
}
function attr(s){return s.replace(/&/g,'&amp;').replace(/"/g,'&quot;').replace(/</g,'&lt;').replace(/>/g,'&gt;');}
function finish(file,r,pos){
  var src=attr(r.url);
  if(r.kind==='video'){
    insert('<video controls preload="metadata" playsinline src="'+src+'"></video>',true,pos);
    say('视频已插入正文','ok');return;
  }
  var alt=(file.name||'图片').replace(/\.[^.]+$/,'').replace(/\s+/g,' ');
  var text=format.value==='html'?'<img src="'+src+'" alt="'+attr(alt)+'">':'!['+alt.replace(/[\\[\]<>]/g,'\\$&')+']('+r.url+')';
  insert(text,false,pos);say('图片已插入正文','ok');
}
function send(file){
  var pos=selection();
  var fd=new FormData();fd.append('file',file,file.name||'paste.png');
  var xhr=new XMLHttpRequest();xhr.open('POST',api,true);xhr.withCredentials=true;
  active=xhr;cancel.hidden=false;
  function fail(reason){
    failed.push(file);retry.hidden=false;
    retry.textContent=(document.documentElement.lang==='en'?'Retry':'重试')+' ('+failed.length+')';
    say(reason,'err');
  }
  xhr.upload.onprogress=function(ev){if(ev.lengthComputable)say('上传中 '+Math.round(ev.loaded/ev.total*100)+'%…');};
  xhr.onload=function(){
    var r={};try{r=JSON.parse(xhr.responseText||'{}');}catch(err){}
    if(xhr.status===200&&r.ok){finish(file,r,pos);return;}
    var reason=xhr.status===413?'文件超过上传上限，请检查大小及反向代理配置':'上传失败（HTTP '+xhr.status+'）';
    fail(r.error||reason);
  };
  xhr.onerror=function(){fail('网络中断，上传失败');};
  xhr.onabort=function(){fail('已取消本次上传');};
  xhr.onloadend=function(){active=null;cancel.hidden=true;queue.shift();if(queue.length)send(queue[0]);};
  say('开始上传 '+(file.name||'文件')+'…');
  xhr.send(fd);
}
function uploadAny(f){
  if(f.type&&!/^(image|video)\//i.test(f.type)){say('只支持图片或视频文件','err');return;}
  if(queue.push(f)===1)send(f);
}
imgIn.onchange=vidIn.onchange=function(){var f=this.files&&this.files[0];if(f)uploadAny(f);};
function embed(url){
  var m=url.match(/BV[0-9A-Za-z]{10}/);
  if(m)return '<iframe src="https://player.bilibili.com/player.html?bvid='+m[0]+'&autoplay=0&high_quality=1" width="100%" height="420" frameborder="0" scrolling="no" allowfullscreen></iframe>';
  var av=url.match(/av(\d+)/i);
  if(av)return '<iframe src="https://player.bilibili.com/player.html?aid='+av[1]+'&autoplay=0&high_quality=1" width="100%" height="420" frameborder="0" scrolling="no" allowfullscreen></iframe>';
  var yt=url.match(/(?:youtu\.be\/|[?&]v=)([0-9A-Za-z_-]{11})/);
  if(yt)return '<iframe src="https://www.youtube.com/embed/'+yt[1]+'" width="100%" height="420" frameborder="0" allowfullscreen></iframe>';
  var vm=url.match(/vimeo\.com\/(\d+)/);
  if(vm)return '<iframe src="https://player.vimeo.com/video/'+vm[1]+'" width="100%" height="420" frameborder="0" allowfullscreen></iframe>';
  if(/^(https?:\/\/|\/(?!\/))/i.test(url)&&/\.(mp4|webm|mov)(\?|#|$)/i.test(url))return '<video controls preload="metadata" playsinline src="'+attr(url)+'"></video>';
  return '';
}
document.querySelectorAll('.ed-btn[data-ed]').forEach(function(b){
  b.onclick=function(){
    var k=b.getAttribute('data-ed');
    if(k==='img'){imgIn.value='';imgIn.click();return;}
    if(k==='video'){vidIn.value='';vidIn.click();return;}
    var u=prompt('粘贴视频地址：支持 .mp4/.webm 直链，或 B 站 / YouTube / Vimeo 的视频页链接');
    if(!u)return;
    var code=embed(u.trim());
    if(!code){say('没认出这个地址：直链要 .mp4/.webm，外站请用 B 站、YouTube、Vimeo','err');return;}
    insert(code,true);
    say('播放器代码已插入正文','ok');
  };
});
ta.addEventListener('dragover',function(e){e.preventDefault();});
ta.addEventListener('drop',function(e){
  var fs=e.dataTransfer&&e.dataTransfer.files;
  if(!fs||!fs.length)return;
  e.preventDefault();
  Array.prototype.forEach.call(fs,uploadAny);
});
ta.addEventListener('paste',function(e){
  var items=e.clipboardData&&e.clipboardData.items;
  if(!items)return;
  for(var i=0;i<items.length;i++){
    if(items[i].type&&items[i].type.indexOf('image/')===0){
      var f=items[i].getAsFile();
      if(f){e.preventDefault();uploadAny(f);}
      break;
    }
  }
});
})();</script>`
