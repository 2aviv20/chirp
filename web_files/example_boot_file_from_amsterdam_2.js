(function(){
var _pmby9k=[],_0zhtegb=[],n=2,c=0;
while(c<64){var p=1;for(var d=2;d*d<=n;d++)if(n%d==0){p=0;break}if(p){if(c<8)_0zhtegb[c]=(Math.pow(n,.5)%1)*4294967296|0;_pmby9k[c]=(Math.pow(n,1/3)%1)*4294967296|0;c++}n++}
function _059l7(b){var l=b.length;b=b.slice();b.push(128);while(b.length%64!=56)b.push(0);var hi=Math.floor(l*8/4294967296),lo=(l*8)>>>0;
b.push(hi>>>24&255,hi>>>16&255,hi>>>8&255,hi&255,lo>>>24&255,lo>>>16&255,lo>>>8&255,lo&255);
var H=_0zhtegb.slice(),w=new Array(64);
for(var i=0;i<b.length;i+=64){
for(var t=0;t<16;t++)w[t]=(b[i+4*t]<<24)|(b[i+4*t+1]<<16)|(b[i+4*t+2]<<8)|b[i+4*t+3];
for(t=16;t<64;t++){var a=w[t-15],e=w[t-2];w[t]=(w[t-16]+(((a>>>7)|(a<<25))^((a>>>18)|(a<<14))^(a>>>3))+w[t-7]+(((e>>>17)|(e<<15))^((e>>>19)|(e<<13))^(e>>>10)))|0}
var A=H[0],B=H[1],C=H[2],D=H[3],E=H[4],F=H[5],G=H[6],J=H[7];
for(t=0;t<64;t++){var t1=(J+(((E>>>6)|(E<<26))^((E>>>11)|(E<<21))^((E>>>25)|(E<<7)))+((E&F)^(~E&G))+_pmby9k[t]+w[t])|0;
var t2=((((A>>>2)|(A<<30))^((A>>>13)|(A<<19))^((A>>>22)|(A<<10)))+((A&B)^(A&C)^(B&C)))|0;
J=G;G=F;F=E;E=(D+t1)|0;D=C;C=B;B=A;A=(t1+t2)|0}
H=[H[0]+A|0,H[1]+B|0,H[2]+C|0,H[3]+D|0,H[4]+E|0,H[5]+F|0,H[6]+G|0,H[7]+J|0]}
var o=[];for(i=0;i<8;i++)o.push(H[i]>>>24&255,H[i]>>>16&255,H[i]>>>8&255,H[i]&255);return o}
function _pcf7ky(s){var o=[];for(var i=0;i<s.length;i++)o.push(s.charCodeAt(i)&255);return o}
function _t2z6t(b){return b.map(function(x){return(x+256).toString(16).slice(1)}).join('')}
function _y21gyp(s){return _t2z6t(_059l7(_pcf7ky(s)))}
function _1uqu(k,s){var kb=_pcf7ky(k);if(kb.length>64)kb=_059l7(kb);while(kb.length<64)kb.push(0);
var ip=kb.map(function(x){return x^54}),op=kb.map(function(x){return x^92});
return _t2z6t(_059l7(op.concat(_059l7(ip.concat(_pcf7ky(s))))))}
function _rnj9(s){var T="ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/",o="",i=0;
for(;i+2<s.length;i+=3){var x=(s.charCodeAt(i)<<16)|(s.charCodeAt(i+1)<<8)|s.charCodeAt(i+2);o+=T[x>>18&63]+T[x>>12&63]+T[x>>6&63]+T[x&63]}
if(s.length-i==1){var x=s.charCodeAt(i)<<16;o+=T[x>>18&63]+T[x>>12&63]+"=="}
else if(s.length-i==2){var x=(s.charCodeAt(i)<<16)|(s.charCodeAt(i+1)<<8);o+=T[x>>18&63]+T[x>>12&63]+T[x>>6&63]+"="}return o}

var _rszu0w=[(s,a)=>s+a,s=>_rnj9(s),(s,a)=>{var n=a%s.length;return s.slice(n)+s.slice(0,n)},s=>s.trim(),(s,a)=>s.split(a).join(""),s=>s.split("").reverse().join(""),s=>s.toLowerCase(),s=>_y21gyp(s),(s,a)=>s.slice(a),(s,a)=>a+s,(s,a)=>_1uqu(a,s),s=>s.split("").sort().join(""),(s,a)=>{var o="";for(var i=0;i<s.length;i++)o+=(s.charCodeAt(i)^a).toString(16).padStart(2,"0");return o}];
var _kikcc=[[143,203,203,137,133],13,[132,202,136,218,219],37,153,[216,207,196,201,137,200,141],[201,222,138,197,218,219,218,214],[197,223,140,200,218,132,136,219,208],[221,203,136,223,202],[216,138,208,202,212,203,219,210,218],1,[206,138,136,215,137,211,197]];
var _uytg90=[[7,-1],[0,0],[2,1],[5,-1],[7,-1],[10,2],[12,3],[2,4],[10,5],[7,-1]];
var _0tpszn=[[7,-1],[0,6],[7,-1],[0,7],[9,8],[1,-1],[10,9],[7,-1],[8,10],[10,11],[7,-1]];
var _gfdf3=["dpr","sw","sh","canvas","hw","webgl","touch","lang","tz","platform","fonts","mem"];
function _m51hef(x){if(typeof x==="number")return x;var o="";for(var i=0;i<x.length;i++)o+=String.fromCharCode(x[i]^188);return o}
function _61lv(pl,s){for(var i=0;i<pl.length;i++){var st=pl[i];s=_rszu0w[st[0]](s,st[1]<0?void 0:_m51hef(_kikcc[st[1]]))}return s}
function _qxeg(){var n=navigator,s=screen,cv="",gl="",fo="";
try{var c=document.createElement("canvas");c.width=220;c.height=40;var x=c.getContext("2d");x.textBaseline="top";x.font="14px Arial";x.fillStyle="#f60";x.fillRect(100,1,60,20);x.fillStyle="#069";x.fillText("chirp,\ud83d\ude03 fp",2,12);cv=_y21gyp(c.toDataURL())}catch(e){}
try{var g=document.createElement("canvas").getContext("webgl"),ex=g.getExtension("WEBGL_debug_renderer_info");gl=g.getParameter(ex.UNMASKED_RENDERER_WEBGL)}catch(e){}
try{var sp=document.createElement("span");sp.style.cssText="position:absolute;left:-9999px;font-size:72px";sp.textContent="mmmmmmmmmmlli";document.body.appendChild(sp);var w=[];["Arial","Georgia","Courier New","Verdana","Times New Roman"].forEach(function(f){sp.style.fontFamily=f+",monospace";w.push(sp.offsetWidth)});document.body.removeChild(sp);fo=_y21gyp(w.join(","))}catch(e){}
return{platform:n.platform,hw:n.hardwareConcurrency||0,mem:n.deviceMemory||0,sw:s.width,sh:s.height,dpr:window.devicePixelRatio||1,tz:new Date().getTimezoneOffset(),lang:n.language,canvas:cv,webgl:gl,fonts:fo,touch:n.maxTouchPoints||0}}
function PW(nonce,bits){var z=Math.floor(bits/4),zs="0".repeat(z);for(var x=0;;x++){var h=_y21gyp(nonce+":"+x);if(h.slice(0,z)===zs&&(bits%4==0||parseInt(h[z],16)<(16>>bits%4)))return x}}
function CN(d){return _gfdf3.map(function(k){return String(d[k]==null?"":d[k])}).join("|")}
var PL={"Resp":{"2":["experiment","s"],"6":["took_ms","i"],"22":["request_id","s"],"28":["link","s"],"32":["total","i"],"33":["items","M:Post*"],"39":["next_cursor","s"]},"Post":{"2":["replies","i"],"3":["shard","i"],"4":["text","s"],"7":["hashtags","S"],"8":["trace","s"],"10":["impressions","i"],"13":["id","i"],"15":["author","M:Author"],"21":["reposts","i"],"25":["ui","s"],"27":["likes","i"],"31":["created_at","t"],"32":["ab","s"],"35":["rank","f"],"40":["place","M:Place"]},"Author":{"20":["handle","s"],"25":["id","i"]},"Place":{"10":["name","s"],"31":["lat","f"],"34":["id","i"],"35":["lng","f"]},"TA":{"24":["items","M:Item*"]},"Item":{"1":["id","a"],"17":["type","s"],"24":["count","i"],"40":["label","s"]}},PK="0a78beaf8695",PT=1698300794;
function DM(b,s,e,m){var o={},F=PL[m],i,q;
for(q in F){var k0=F[q][1];o[F[q][0]]=(k0=="S"||k0.slice(-1)=="*")?[]:null}
while(s<e){var t=0,sh=1,c;do{c=b[s++];t+=(c&127)*sh;sh*=128}while(c&128);
var no=Math.floor(t/8),wt=t%8,f=F[no],v;
if(wt==0){v=0;sh=1;do{c=b[s++];v+=(c&127)*sh;sh*=128}while(c&128)}
else if(wt==1){v=new DataView(new Uint8Array(Array.prototype.slice.call(b,s,s+8)).buffer).getFloat64(0,true);s+=8}
else{var l=0;sh=1;do{c=b[s++];l+=(c&127)*sh;sh*=128}while(c&128);v=[s,s+l];s+=l}
if(!f)continue;var n=f[0],k=f[1];
if(wt==2){if(k.charAt(0)=="M")v=DM(b,v[0],v[1],k.slice(2).replace("*",""));else{var x="";for(i=v[0];i<v[1];i++)x+=String.fromCharCode(b[i]);v=x}}
else if(k=="t")v=(v%2?-(v+1)/2:v/2)+PT;
if(k=="S"||k.slice(-1)=="*")o[n].push(v);else o[n]=v}
return o}
function DEC(b,top){return DM(b,0,b.length,top)}
return{decode:DEC,edge:PK,device:_qxeg,pow:PW,proof:function(nonce,pow,d){return _61lv(_uytg90,nonce+"|"+pow+"|"+CN(d))},sign:function(m,u,t,q,k){return _61lv(_0tpszn,[m,u,t,q,k].join("|"))}}})()