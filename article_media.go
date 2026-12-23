package main

import (
	"crypto/sha256"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	xhtml "golang.org/x/net/html"
)

const thumbWidth = 640

var thumbPattern = regexp.MustCompile(`(?i)^[a-z0-9_-][a-z0-9._-]*\.(jpg|jpeg|png|webp)$`)
var thumbLock sync.Mutex

func validThumbName(name string) bool {
	return thumbPattern.MatchString(name) && !strings.Contains(name, "..")
}

func localPhoto(file string) (image.Config, os.FileInfo, bool) {
	fi, err := os.Lstat(file)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxPostImage {
		return image.Config{}, nil, false
	}
	f, err := os.Open(file)
	if err != nil {
		return image.Config{}, nil, false
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(io.LimitReader(f, 512<<10))
	return cfg, fi, err == nil && cfg.Width > thumbWidth && cfg.Height > 0 && cfg.Height <= 16000000/cfg.Width
}

// 只在浏览器选择小图时生成，按文件版本缓存。失败时由原图兜底。
func (a *App) thumbnail(full string) string {
	if a.Cfg.BaseDir == "" {
		return ""
	}
	cfg, fi, ok := localPhoto(full)
	if !ok {
		return ""
	}
	key := sha256.Sum256([]byte(fmt.Sprintf("%s/%d/%d", full, fi.ModTime().UnixNano(), fi.Size())))
	dir := filepath.Join(a.Cfg.BaseDir, "data", "thumbs")
	suffix := ".jpg"
	if strings.EqualFold(filepath.Ext(full), ".png") || strings.EqualFold(filepath.Ext(full), ".webp") {
		suffix = ".png"
	}
	dst := filepath.Join(dir, fmt.Sprintf("%x%s", key, suffix))
	if _, err := os.Stat(dst); err == nil {
		return dst
	}
	thumbLock.Lock()
	defer thumbLock.Unlock()
	if _, err := os.Stat(dst); err == nil {
		return dst
	}
	f, err := os.Open(full)
	if err != nil {
		return ""
	}
	defer f.Close()
	src, _, err := image.Decode(io.LimitReader(f, maxPostImage))
	if err != nil || src.Bounds().Dx() != cfg.Width || src.Bounds().Dy() != cfg.Height {
		return ""
	}
	h := max(1, (cfg.Height*thumbWidth+cfg.Width/2)/cfg.Width)
	small := image.NewRGBA(image.Rect(0, 0, thumbWidth, h))
	draw.ApproxBiLinear.Scale(small, small.Bounds(), src, src.Bounds(), draw.Src, nil)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return ""
	}
	temp, err := os.CreateTemp(dir, "image-*")
	if err != nil {
		return ""
	}
	defer os.Remove(temp.Name())
	if suffix == ".png" {
		err = png.Encode(temp, small)
	} else {
		err = jpeg.Encode(temp, small, &jpeg.Options{Quality: 83})
	}
	closeErr := temp.Close()
	if err != nil || closeErr != nil {
		return ""
	}
	if err := os.Rename(temp.Name(), dst); err != nil {
		return ""
	}
	return dst
}

func (a *App) articleImages(content string) string {
	if !strings.Contains(content, "<") {
		return content
	}
	z := xhtml.NewTokenizer(strings.NewReader(content))
	var b strings.Builder
	first := true
	for {
		kind := z.Next()
		if kind == xhtml.ErrorToken {
			return b.String()
		}
		if kind != xhtml.StartTagToken && kind != xhtml.SelfClosingTagToken {
			b.Write(z.Raw())
			continue
		}
		raw := z.Raw()
		if len(raw) < 4 || !strings.EqualFold(string(raw[:4]), "<img") {
			b.Write(raw)
			continue
		}
		tok := z.Token()
		if tok.Data != "img" {
			b.Write(raw)
			continue
		}
		attrs := map[string]string{}
		for _, attr := range tok.Attr {
			attrs[attr.Key] = attr.Val
		}
		add := func(key, val string) {
			if _, exists := attrs[key]; !exists {
				tok.Attr = append(tok.Attr, xhtml.Attribute{Key: key, Val: val})
			}
		}
		if !first {
			add("loading", "lazy")
		}
		first = false
		add("decoding", "async")
		src := attrs["src"]
		if name, ok := strings.CutPrefix(src, "/static/uploads/"); ok && validThumbName(name) && attrs["srcset"] == "" && a.Cfg.UploadDir != "" {
			if cfg, _, ok := localPhoto(filepath.Join(a.Cfg.UploadDir, name)); ok {
				add("srcset", src+"?thumb=640 640w, "+src+" "+strconv.Itoa(cfg.Width)+"w")
				add("sizes", "(max-width: 700px) 92vw, 840px")
				if attrs["width"] == "" && attrs["height"] == "" {
					add("width", strconv.Itoa(cfg.Width))
					add("height", strconv.Itoa(cfg.Height))
				}
			}
		}
		b.WriteString(tok.String())
	}
}

func readingPosition(p *Post, lang string) string {
	return `<script>(function(){
 const content=document.querySelector('.article-card .content');
 if(!content)return;
 const key='myblog.read.'+location.pathname, version='` + fmt.Sprintf("%x", sha256.Sum256([]byte(p.UpdatedAt))) + `';
 const height=()=>content.offsetHeight-innerHeight;
 function read(){try{return JSON.parse(localStorage.getItem(key));}catch(e){return null;}}
 const saved=read();
 if(!location.hash&&saved&&saved.version===version&&saved.ratio>0&&saved.ratio<1){
  const button=document.createElement('button');
  button.className='mini resume-reading';button.type='button';
  button.textContent='` + tr(lang, "继续上次阅读", "Resume reading") + ` · '+Math.round(saved.ratio*100)+'%';
  content.before(button);
  button.onclick=function(){button.remove();scrollTo(0,scrollY+content.getBoundingClientRect().top+saved.ratio*Math.max(0,height()));};
 }
 let timer,scrolled=false;
 function save(){
  if(!scrolled||height()<innerHeight)return;
  const ratio=-content.getBoundingClientRect().top/height();
  try{
   if(ratio>=0.98)localStorage.removeItem(key);
   else if(ratio>0.02)localStorage.setItem(key,JSON.stringify({ratio:ratio,version:version}));
  }catch(e){}
 }
 addEventListener('scroll',function(){scrolled=true;clearTimeout(timer);timer=setTimeout(save,400);},{passive:true});
 addEventListener('pagehide',save);
})();</script>`
}
