package main

// postEditorMediaScript 是正文编辑器的媒体小工具条：
// 选文件 → 传到 /admin/post/upload → 按当前格式往光标处插一段引用；支持拖拽与粘贴截图。
const postEditorMediaScript = `<script>(function(){
var ta=document.getElementById('edContent');if(!ta)return;
var msg=document.getElementById('edMsg'),imgIn=document.getElementById('edPickImg'),vidIn=document.getElementById('edPickVideo');
var api='/admin/post/upload';
function say(t,kind){if(!msg)return;msg.textContent=t;msg.className='ed-msg'+(kind?' '+kind:'');if(kind!=='err'){clearTimeout(say.t);say.t=setTimeout(function(){msg.textContent='';msg.className='ed-msg';},4500);}}
function insert(text,block){
  var s=ta.selectionStart,e=ta.selectionEnd,v=ta.value,before=v.slice(0,s),after=v.slice(e);
  if(s===0&&e===0&&v){s=e=v.length;before=v;after='';}
  if(block){
    if(before&&!/\n\s*$/.test(before))before+='\n\n';else if(before&&!/\n\n$/.test(before))before+='\n';
    if(after&&!/^\s*\n/.test(after))after='\n\n'+after;
    ta.value=before+text+after;
  }else{ta.value=before+text+after;}
  ta.selectionStart=ta.selectionEnd=(before+text).length;
  ta.focus();ta.dispatchEvent(new Event('input'));
}
function send(file,onDone){
  var fd=new FormData();fd.append('file',file,file.name||'paste.png');
  var xhr=new XMLHttpRequest();xhr.open('POST',api,true);xhr.withCredentials=true;
  xhr.upload.onprogress=function(ev){if(ev.lengthComputable)say('上传中 '+Math.round(ev.loaded/ev.total*100)+'%…');};
  xhr.onload=function(){
    var r={};try{r=JSON.parse(xhr.responseText||'{}');}catch(err){}
    if(xhr.status===200&&r.ok){onDone(r);}else{say(r.error||('上传失败（HTTP '+xhr.status+'）'),'err');}
  };
  xhr.onerror=function(){say('网络中断，上传失败','err');};
  say('开始上传 '+(file.name||'文件')+'…');
  xhr.send(fd);
}
function altName(n){return (n||'图片').replace(/\.[^.]+$/,'');}
function finishImage(f,r){insert('!['+altName(f.name)+']('+r.url+')',false);say('图片已插入正文','ok');}
function finishVideo(f,r){insert('<video controls preload="metadata" playsinline src="'+r.url+'"></video>',true);say('视频已插入正文','ok');}
function uploadAny(f){
  var t=(f.type||'').toLowerCase();
  if(t.indexOf('image/')===0)return send(f,function(r){finishImage(f,r);});
  if(t.indexOf('video/')===0)return send(f,function(r){finishVideo(f,r);});
  say('只支持图片或视频文件','err');
}
imgIn.onchange=function(){var f=this.files&&this.files[0];if(f)send(f,function(r){finishImage(f,r);});};
vidIn.onchange=function(){var f=this.files&&this.files[0];if(f)send(f,function(r){finishVideo(f,r);});};
function embed(url){
  var m=url.match(/BV[0-9A-Za-z]{10}/);
  if(m)return '<iframe src="https://player.bilibili.com/player.html?bvid='+m[0]+'&autoplay=0&high_quality=1" width="100%" height="420" frameborder="0" scrolling="no" allowfullscreen></iframe>';
  var av=url.match(/av(\d+)/i);
  if(av)return '<iframe src="https://player.bilibili.com/player.html?aid='+av[1]+'&autoplay=0&high_quality=1" width="100%" height="420" frameborder="0" scrolling="no" allowfullscreen></iframe>';
  var yt=url.match(/(?:youtu\.be\/|[?&]v=)([0-9A-Za-z_-]{11})/);
  if(yt)return '<iframe src="https://www.youtube.com/embed/'+yt[1]+'" width="100%" height="420" frameborder="0" allowfullscreen></iframe>';
  var vm=url.match(/vimeo\.com\/(\d+)/);
  if(vm)return '<iframe src="https://player.vimeo.com/video/'+vm[1]+'" width="100%" height="420" frameborder="0" allowfullscreen></iframe>';
  if(/\.(mp4|webm|mov)(\?|#|$)/i.test(url))return '<video controls preload="metadata" playsinline src="'+url+'"></video>';
  return '';
}
document.querySelectorAll('.ed-btn').forEach(function(b){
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