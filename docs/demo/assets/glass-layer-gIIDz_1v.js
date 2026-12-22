import{r as Me,j as ve}from"./react-md25gS4K.js";const Ao=o=>!!o&&o!=="transparent"&&!/rgba\(.*,\s*0\)$/.test(o)&&!/\/\s*0\)$/.test(o);function Gt(o,e){const l=[];let d=0,h=0;for(let f=0;f<o.length;f++){const b=o[f];b==="("?d++:b===")"?d--:b===e&&d===0&&(l.push(o.slice(h,f)),h=f+1)}return l.push(o.slice(h)),l.map(f=>f.trim()).filter(Boolean)}const Po=(o,e)=>o.endsWith("%")?e*parseFloat(o)/100:parseFloat(o)||0;function xo(o,e){if(!o)return e/2;const l=/^calc\(([-\d.]+)% ([+-]) ([\d.]+)px\)$/.exec(o);return l?e*Number(l[1])/100+(l[2]==="-"?-1:1)*Number(l[3]):/^-?[\d.]/.test(o)?Po(o,e):o==="left"||o==="top"?0:o==="right"||o==="bottom"?e:e/2}function Zo(o,e,l){let[d,h,f,b]=Gt(o," ");return b?[d==="right"?e-xo(h,e):xo(h,e),f==="bottom"?l-xo(b,l):xo(b,l)]:((d==="top"||d==="bottom"||h==="left"||h==="right")&&([d,h]=[h,d]),[xo(d,e),xo(h,l)])}const aa=new WeakMap;function bo(o,e=""){const l=aa.get(o);if(l&&l.key===e)return l.ok;let d=!1;try{const h=document.createElement("canvas");h.width=h.height=1;const f=h.getContext("2d",{willReadFrequently:!0});f&&(f.drawImage(o,0,0,1,1),f.getImageData(0,0,1,1),d=!0)}catch{}return aa.set(o,{key:e,ok:d}),d}const _o=new WeakMap;function ea(o,e){if(o.complete)return o.naturalWidth>0;if(!e)return!1;let l=_o.get(o);if(!l){const d=l=new Set;_o.set(o,d),o.addEventListener("load",()=>{_o.delete(o),d.forEach(h=>h())},{once:!0})}return l.add(e),!1}const ka=o=>{try{const e=new URL(o,location.href);return e.protocol==="data:"||e.protocol==="blob:"||e.origin===location.origin}catch{return!1}},Uo=new Map;function ba(o){let e=Uo.get(o);return e||(Uo.size>200&&Uo.clear(),e=new Image,ka(o)||(e.crossOrigin="anonymous"),e.decoding="async",e.src=o,Uo.set(o,e)),e}function sa(o,e,l,d,h,f,b){const v=b.objectFit;let C=h.w,y=h.h;if(v!=="fill"){const A=Math.min(h.w/l,h.h/d),D=v==="cover"?Math.max(h.w/l,h.h/d):v==="none"?1:v==="scale-down"?Math.min(1,A):A;C=l*D,y=d*D}const[p,m]=Zo(b.objectPosition,h.w-C,h.h-y),B=f>0||C>h.w+.5||y>h.h+.5;B&&(o.save(),o.beginPath(),o.roundRect(h.x,h.y,h.w,h.h,f),o.clip()),o.drawImage(e,h.x+p,h.y+m,C,y),B&&o.restore()}const na=new WeakMap;let ra=!1;function Ea(o,e,l,d,h,f){if(ra)return;const b=`${l}|${f}|${Math.round(d.w)}x${Math.round(d.h)}`;let v=na.get(e);if(!v||v.key!==b){const C=e.cloneNode(!0),y=[e,...e.querySelectorAll("*")],p=[C,...C.querySelectorAll("*")];y.forEach((B,A)=>{const D=getComputedStyle(B),U=p[A];U.removeAttribute("class"),U.style.fill=D.fill,U.style.stroke=D.stroke,U.style.animation="none"}),C.setAttribute("xmlns","http://www.w3.org/2000/svg"),C.setAttribute("width",String(d.w)),C.setAttribute("height",String(d.h)),C.style.color=l;const m=new Image;m.src=`data:image/svg+xml;charset=utf-8,${encodeURIComponent(new XMLSerializer().serializeToString(C))}`,v={key:b,image:m},na.set(e,v)}ea(v.image,h)&&(bo(v.image)?o.drawImage(v.image,d.x,d.y,d.w,d.h):ra=!0)}function ia(o,e){const l=[];for(const d of o){const h=Gt(d," "),f=[];for(;h.length&&/^-?[\d.]+(%|px)$/.test(h[h.length-1]);)f.unshift(h.pop());if(!h.length)continue;const b=h.join(" ").replace(/currentcolor/gi,e);f.length||l.push({color:b,at:null,px:!1});for(const v of f)l.push({color:b,at:parseFloat(v),px:v.endsWith("px")})}return l.length>1?l:null}function Ta(o,e){const l=/^url\((['"]?)(.*)\1\)$/.exec(o);if(l)return{kind:"url",src:l[2]};const d=/^(repeating-)?(linear|radial)-gradient\(([\s\S]*)\)$/.exec(o);if(!d)return null;const h=!!d[1],f=Gt(d[3],","),b=f[0]??"",v=b.replace(/\bin\s+[\w-]+(\s+\w+\s+hue)?/i,"").trim(),C=v===""&&b!=="";if(d[2]==="linear"){let D=Math.PI,U="",ae=C;if(/^to\s/.test(v)){const E=/top/.test(v)?"t":/bottom/.test(v)?"b":"",O=/left/.test(v)?"l":/right/.test(v)?"r":"";E&&O?U=E+O:D={t:0,r:Math.PI/2,b:Math.PI,l:Math.PI*1.5}[E||O]??Math.PI,ae=!0}else if(/^-?[\d.]+(deg|grad|rad|turn)$/.test(v)){const E=parseFloat(v);D=v.endsWith("turn")?E*Math.PI*2:v.endsWith("grad")?E*Math.PI/200:v.endsWith("rad")?E:E*Math.PI/180,ae=!0}const re=ia(ae?f.slice(1):f,e);return re&&{kind:"linear",repeating:h,stops:re,angle:D,corner:U}}const y=C||/^(circle|ellipse|closest-|farthest-|at\s|-?[\d.]+(px|%))/.test(v),[p="",m="center"]=y?v.split(/\s*\bat\s+/):[],B=p.match(/-?[\d.]+(px|%)/g)??[],A=ia(y?f.slice(1):f,e);return A&&{kind:"radial",repeating:h,stops:A,circle:/circle/.test(p)||B.length===1,extent:/(closest|farthest)-(side|corner)/.exec(p)?.[0]??"farthest-corner",size:B,at:m}}const Wo=new Map;function Ra(o){const e=o.backgroundImage,l=/currentcolor/i.test(e)?`${e}|${o.color}`:e;let d=Wo.get(l);return d||(Wo.size>300&&Wo.clear(),d=Gt(e,",").map(h=>Ta(h,o.color)),Wo.set(l,d)),d}function la(o){const e=/^rgba?\(\s*([\d.]+)\s*,\s*([\d.]+)\s*,\s*([\d.]+)/.exec(o);if(e)return`rgba(${e[1]}, ${e[2]}, ${e[3]}, 0)`;const l=/^([a-z-]+\([^/)]+?)\s*(\/[^)]*)?\)$/.exec(o);return l?`${l[1]} / 0)`:o}function ca(o,e,l,d=1){const h=o.map(p=>p.at===null?null:p.px?p.at/Math.max(e,1e-6):p.at/100);h[0]===null&&(h[0]=0),h[h.length-1]===null&&(h[h.length-1]=1);for(let p=1;p<h.length;p++){if(h[p]===null){let m=p;for(;h[m]===null;)m++;const B=h[p-1],A=Math.max(h[m],B);for(let D=p;D<m;D++)h[D]=B+(A-B)*(D-p+1)/(m-p+1)}h[p]=Math.max(h[p],h[p-1])}let f=[];o.forEach((p,m)=>{const B=h[m],A=o[m-1],D=o[m+1],U=!Ao(p.color),ae=U&&!!A&&Ao(A.color),re=U&&!!D&&Ao(D.color);ae&&f.push([B,la(A.color)]),re&&f.push([B,la(D.color)]),!ae&&!re&&f.push([B,p.color])});let b=f[0][0],v=f[f.length-1][0];const C=v-b;if(l&&C>1e-4){const p=Math.floor(-b/C),m=Math.ceil((d-b)/C)-p;if(m>200)return null;const B=f;f=[];for(let A=p;A<p+m;A++)for(const[D,U]of B)f.push([D+A*C,U]);b+=p*C,v=b+m*C}const y=Math.max(v-b,.02/Math.max(e,1e-6));return{from:b,to:b+y,stops:f.map(([p,m])=>[Math.min(1,Math.max(0,(p-b)/y)),m])}}function Ba(o,e,l,d){if(e.kind==="linear"){let D=e.angle;if(e.corner){const j=Math.atan2(d,l);D={tr:j,br:Math.PI-j,bl:Math.PI+j,tl:-j}[e.corner]??j}const U=Math.sin(D),ae=Math.cos(D),re=Math.abs(l*U)+Math.abs(d*ae),E=ca(e.stops,re,e.repeating);if(!E)return;const O=j=>l/2+U*re*(j-.5),Se=j=>d/2-ae*re*(j-.5),T=o.createLinearGradient(O(E.from),Se(E.from),O(E.to),Se(E.to));for(const[j,be]of E.stops)T.addColorStop(j,be);o.fillStyle=T,o.fillRect(0,0,l,d);return}const[h,f]=Zo(e.at,l,d),b=[Math.abs(h),Math.abs(l-h)],v=[Math.abs(f),Math.abs(d-f)],C=e.extent.startsWith("closest")?Math.min:Math.max;let y=C(...b),p=C(...v);if(e.size.length?(y=Po(e.size[0],l),p=e.size[1]?Po(e.size[1],d):y):e.circle?y=p=e.extent.endsWith("corner")?Math.hypot(y,p):C(y,p):e.extent.endsWith("corner")&&(y*=Math.SQRT2,p*=Math.SQRT2),y<.01||p<.01)return;const m=ca(e.stops,y,e.repeating,Math.hypot(Math.max(...b)/y,Math.max(...v)/p));if(!m)return;const B=Math.max(0,y*m.from),A=o.createRadialGradient(0,0,B,0,0,Math.max(y*m.to,B+.001));for(const[D,U]of m.stops)A.addColorStop(D,U);o.save(),o.translate(h,f),o.scale(1,p/y),o.fillStyle=A,o.fillRect(-h,-f*y/p,l,d*y/p),o.restore()}function Ca(o,e,l,d,h){const f=Ra(e),b=Gt(e.backgroundSize,","),v=Gt(e.backgroundPosition,","),C=Gt(e.backgroundRepeat,",");for(let y=f.length-1;y>=0;y--){const p=f[y];if(!p)continue;let m=null,B=l.w,A=l.h;if(p.kind==="url"){if(m=ba(p.src),!ea(m,h)||!bo(m))continue;B=m.naturalWidth,A=m.naturalHeight}const D=b[y%b.length]??"auto";if(D==="cover"||D==="contain"){const $=(D==="cover"?Math.max:Math.min)(l.w/B,l.h/A);B*=$,A*=$}else{const[$="auto",S="auto"]=Gt(D," "),K=B/A;$!=="auto"&&(B=Po($,l.w)),S!=="auto"&&(A=Po(S,l.h)),m&&$!=="auto"&&S==="auto"&&(A=B/K),m&&$==="auto"&&S!=="auto"&&(B=A*K)}if(!(B>=.5&&A>=.5))continue;const[U,ae]=Zo(v[y%v.length]??"0% 0%",l.w-B,l.h-A),re=C[y%C.length]??"repeat",[E,O=E]=re.split(" "),Se=re!=="repeat-y"&&E!=="no-repeat",T=re!=="repeat-x"&&O!=="no-repeat",j=l.x+U,be=l.y+ae,se=Se?Math.floor((d.x-j)/B):0,ce=Se?Math.floor((d.x+d.w-j-.01)/B):0,st=T?Math.floor((d.y-be)/A):0,Ce=T?Math.floor((d.y+d.h-be-.01)/A):0;if(!((ce-se+1)*(Ce-st+1)>400))try{for(let $=st;$<=Ce;$++)for(let S=se;S<=ce;S++)o.save(),o.translate(j+S*B,be+$*A),m?o.drawImage(m,0,0,B,A):Ba(o,p,B,A),o.restore()}catch{o.restore()}}}function La(o,e,l,d,h,f,b,v){const C=e.textContent??"";let y=C.replace(/\s+/g," ").trim();if(!y)return;v.selectNodeContents(e);const p=[...v.getClientRects()].filter(O=>O.width>.5);if(!p.some(b))return;const m=l.textTransform;m==="uppercase"?y=y.toLocaleUpperCase(f):m==="lowercase"?y=y.toLocaleLowerCase(f):m==="capitalize"&&(y=y.replace(/(^|\s)(\S)/g,(O,Se,T)=>Se+T.toUpperCase()));const B=l.direction==="rtl";o.font=`${l.fontStyle} ${l.fontWeight} ${l.fontSize} ${l.fontFamily}`,"letterSpacing"in o&&(o.letterSpacing=l.letterSpacing==="normal"?"0px":l.letterSpacing),o.direction=B?"rtl":"ltr",o.textAlign="left",o.fillStyle=l.color,o.textBaseline="alphabetic";const A=o.measureText("Hgİş"),D=A.fontBoundingBoxAscent,U=A.fontBoundingBoxDescent,ae=o.measureText(" ").width,re=y.split(" ");let E=0;p.forEach((O,Se)=>{let T="";if(Se===p.length-1)T=re.slice(E).join(" ");else for(;E<re.length;){const se=T?`${T} ${re[E]}`:re[E];if(T&&o.measureText(se).width>O.width+1)break;T=se,E++}if(!T||!b(O))return;const j=Se===0&&!B&&/^\s/.test(C)&&O.width-o.measureText(T).width>ae*.5?ae:0,be=O.top-h+(O.height-(D+U))/2+D;o.fillText(T,O.left-d+j,be)})}let Dt;function Aa(o,e,l,d){const h=o.getTransform(),f=h.a,b=h.d,v=Math.max(0,Math.floor(e.x*f+h.e)),C=Math.max(0,Math.floor(e.y*b+h.f)),y=Math.min(o.canvas.width,Math.ceil((e.x+e.w)*f+h.e))-v,p=Math.min(o.canvas.height,Math.ceil((e.y+e.h)*b+h.f))-C;if(y<1||p<1)return;const m=Math.ceil(d*f*3);Dt??=document.createElement("canvas"),Dt.width=y+2*m,Dt.height=p+2*m;const B=Dt.getContext("2d");B&&(B.imageSmoothingEnabled=!1,B.drawImage(o.canvas,v,C,y,p,m,m,y,p),B.drawImage(Dt,m,m,1,p,0,m,m,p),B.drawImage(Dt,m+y-1,m,1,p,m+y,m,m,p),B.drawImage(Dt,0,m,y+2*m,1,0,0,y+2*m,m),B.drawImage(Dt,0,m+p-1,y+2*m,1,0,m+p,y+2*m,m),o.save(),o.beginPath(),o.roundRect(e.x,e.y,e.w,e.h,l),o.clip(),o.setTransform(1,0,0,1,0,0),o.globalAlpha=1,o.clearRect(v,C,y,p),o.filter=`blur(${d*f}px)`,o.drawImage(Dt,v-m,C-m),o.restore())}function Fa(o,e){const l=o.position!=="static",d=(l||e)&&o.zIndex!=="auto"&&parseInt(o.zIndex,10)||0;return d?[d<0?0:3,d]:[l||o.opacity!=="1"||o.transform!=="none"||o.filter!=="none"||o.isolation==="isolate"||(o.backdropFilter||"none")!=="none"?2:1,0]}function Na(o,e){if(!o||o==="none")return null;const l=/^path\((?:[a-z-]+\s*,\s*)?["'](.*)["']\)$/s.exec(o);if(l){const U=new Path2D;return U.addPath(new Path2D(l[1]),new DOMMatrix().translate(e.x,e.y)),U}const d=/^inset\((.*)\)$/s.exec(o);if(!d)return null;const[h,f=""]=d[1].split(/\s+round\s+/),b=(U,ae)=>U.endsWith("%")?parseFloat(U)/100*ae:parseFloat(U)||0,v=h.trim().split(/\s+/),C=b(v[0],e.h),y=b(v[1]??v[0],e.w),p=b(v[2]??v[0],e.h),m=b(v[3]??v[1]??v[0],e.w),B=Math.max(0,e.w-m-y),A=Math.max(0,e.h-C-p),D=new Path2D;return D.roundRect(e.x+m,e.y+C,B,A,Math.min(f?b(f.trim().split(/\s+/)[0],Math.min(B,A)):0,B/2,A/2)),D}const ha=o=>o.width<=0||o.height<=0||o.width<=1&&o.height<=1;let Go;function Pa(o){if(Go?.of===o)return Go.is;let e;try{e=Intl.getCanonicalLocales(o)[0]}catch{}return Go={of:o,is:e},e}function va(o,e,l){const{origin:d,region:h,pinnedIn:f,skip:b,onStale:v,cacheKey:C=document.documentElement.className,found:y}=l,p=d.left,m=d.top,B=[],A=E=>!h||E.right>h.left&&E.left<h.right&&E.bottom>h.top&&E.top<h.bottom,D=Pa(document.documentElement.lang),U=document.createRange(),ae=(E,O,Se=!1,T=getComputedStyle(E),j)=>{if(b?.(E)||T.display==="none"||T.visibility==="hidden")return;const be=O*Number(T.opacity);if(be<.01)return;if(!Se&&E!==e&&(T.position==="fixed"||T.position==="sticky")){B.push({element:E,opacity:O}),y?.pinned.push(E);return}const se=()=>{const $=/flex|grid/.test(T.display),S=[];for(const K of E.childNodes){if(!(K instanceof Element)){S.push({node:K,childStyle:null,layer:1,z:0});continue}const J=getComputedStyle(K);let Re;if(J.position!=="fixed"&&J.position!=="sticky"&&J.display!=="contents"&&(Re=K.getBoundingClientRect(),ha(Re)||!A(Re)))continue;const[q,G]=Fa(J,$);S.push({node:K,childStyle:J,layer:q,z:G,rect:Re})}S.sort((K,J)=>K.layer-J.layer||K.z-J.z);for(const{node:K,childStyle:J,rect:Re}of S)J?ae(K,be,!1,J,Re):K.nodeType===Node.TEXT_NODE&&(o.globalAlpha=be,La(o,K,T,p,m,D,A,U))};if(T.display==="contents"){se();return}const ce=j??E.getBoundingClientRect();if(ha(ce)||!A(ce))return;if(y){if(Se)y.touched=!0;else if(!y.loose){const $=E.style;y.loose=T.animationName!=="none"||T.backgroundImage!=="none"&&T.backgroundAttachment.includes("fixed")||!!$&&!!($.transform||$.translate||$.rotate||$.scale)}}const st={x:ce.left-p,y:ce.top-m,w:ce.width,h:ce.height},Ce=Na(T.clipPath,st);Ce&&(o.save(),o.clip(Ce));try{re(E,T,ce,st,be,se)}finally{Ce&&o.restore()}},re=(E,O,Se,T,j,be)=>{const se=Math.min(parseFloat(O.borderTopLeftRadius)||0,Se.width/2,Se.height/2),ce=/blur\(([\d.]+)px\)/.exec(O.backdropFilter);ce&&Aa(o,T,se,Number(ce[1])),o.globalAlpha=j;const st=O.backgroundClip!=="text";if(st&&Ao(O.backgroundColor)&&(o.beginPath(),o.roundRect(T.x,T.y,T.w,T.h,se),o.fillStyle=O.backgroundColor,o.fill()),st&&O.backgroundImage!=="none"){const S={...T};h&&(S.x=Math.max(T.x,h.left-p),S.y=Math.max(T.y,h.top-m),S.w=Math.min(T.x+T.w,h.right-p)-S.x,S.h=Math.min(T.y+T.h,h.bottom-m)-S.y);const K=O.backgroundAttachment.includes("fixed")?{x:-p,y:-m,w:innerWidth,h:innerHeight}:T;o.save(),o.beginPath(),o.roundRect(T.x,T.y,T.w,T.h,se),o.clip(),Ca(o,O,K,S,v),o.restore()}const Ce=parseFloat(O.borderTopWidth)||0;if(Ce>0&&O.borderTopStyle!=="none"&&Ao(O.borderTopColor)&&(o.beginPath(),o.roundRect(T.x+Ce/2,T.y+Ce/2,T.w-Ce,T.h-Ce,Math.max(0,se-Ce/2)),o.lineWidth=Ce,o.strokeStyle=O.borderTopColor,o.setLineDash(O.borderTopStyle==="dashed"?[4,3]:[]),o.stroke(),o.setLineDash([])),E instanceof SVGSVGElement){Ea(o,E,O.color,T,v,C);return}if(E instanceof HTMLCanvasElement){E.width&&E.height&&bo(E)&&o.drawImage(E,T.x,T.y,T.w,T.h);return}if(E instanceof HTMLImageElement){const S=E.currentSrc||E.src;if(!S)return;const K=E.complete&&E.naturalWidth&&bo(E,S)?E:ba(S);ea(K,v)&&bo(K,S)&&sa(o,K,K.naturalWidth,K.naturalHeight,T,se,O);return}if(E instanceof HTMLVideoElement){E.readyState>=2&&E.videoWidth&&bo(E,E.currentSrc)&&sa(o,E,E.videoWidth,E.videoHeight,T,se,O);return}const $=E!==e&&O.overflow!=="visible"&&E!==document.body&&E!==document.documentElement;$&&(o.save(),o.beginPath(),o.roundRect(T.x,T.y,T.w,T.h,se),o.clip()),be(),$&&o.restore()};ae(e,1);for(let E=0;E<B.length;E++){if(f){const O=B[E].element.getBoundingClientRect();if(!(O.right>f.left&&O.left<f.right&&O.bottom>f.top&&O.top<f.bottom))continue}ae(B[E].element,B[E].opacity,!0)}o.globalAlpha=1}function za(o,e,l,d,h){va(o,e,{...h,origin:l,region:{left:l.left-d,top:l.top-d,right:l.left+l.width+d,bottom:l.top+l.height+d}})}function yt(o,e,{omega:l,zeta:d},h){const f=o.x-e;if(d>.9995){const C=o.v+l*f,y=Math.exp(-l*h);o.x=e+(f+C*h)*y,o.v=(o.v-l*C*h)*y}else{const C=l*Math.sqrt(1-d*d),y=(o.v+d*l*f)/C,p=Math.exp(-d*l*h),m=Math.cos(C*h),B=Math.sin(C*h),A=(f*m+y*B)*p;o.x=e+A,o.v=p*C*(y*m-f*B)-d*l*A}const b=Math.max(1,Math.abs(e)),v=Math.abs(o.x-e)<5e-4*b&&Math.abs(o.v)<.005*b;return v&&(o.x=e,o.v=0),!v}const Fo={amount:3.55,stack:3,select:.45,selectReach:1.6,selectSpread:1.2,selectLeave:.5,reach:1.65,spread:3,hold:.2,riseSpeed:60,fadeSpeed:5.5,spreadSpeed:5,cover:.9,coverUntil:.1,coverFadeSpeed:10,halo:.35},te={line:1,band:.7,depth:.58,fall:1,soft:1,gain:1.8,dim:.65,under:.08,underFull:.24,reach:.55,reachMin:24,reachMax:96,near:.25,mid:.35,far:.4,bounce:.6,tint:1},Ko={...Fo,reach:.7,spread:.7,riseSpeed:24,coverUntil:.5};({...Fo});({...Ko});const Tt={strength:.3,strengthDark:.16,press:1,size:.9,sizeMin:36,sizeMax:180,rise:.24,riseBounce:.2,fade:.42},Rt={press:{omega:16,zeta:.6},hoverX:{omega:17,zeta:.42},hoverY:{omega:12,zeta:.34},dropletOut:{omega:5,zeta:.72},dropletIn:{omega:13,zeta:.7},budBody:{omega:9,zeta:.6},budOut:{omega:10.8,zeta:.75},budIn:{omega:31.46,zeta:1}},we={smallUntil:72,smallReach:4,smallReachPerPx:.15,reach:3,reachPerPx:.04,reachMax:10,resistance:.55,follow:.18,followPerPx:5e-4,release:.5,releaseBounce:.42,stretch:.5,stretchPerSpeed:7e-5,stretchPerDrift:5e-5,smallStretchMax:.2,stretchMax:.12,driftIn:12,driftOut:10},Ht={on:!0,reach:1.2,reachMin:2,reachMax:6,light:.07,lightFade:1};function ya(o){return Math.min(Math.max(Ht.reach*o,Ht.reachMin),Math.max(Ht.reachMin,Ht.reachMax))}const Bt={wait:.117,lead:.05,stagger:.02,from:.5,seed:.35,grown:.55,grownStep:.05,overshoot:.06,softness:.26},Ho=new WeakSet;let Da="default";const ua=new Set;function Oa(o){return ua.add(o),()=>{ua.delete(o)}}const Ia=o=>o??Da,Ua=`[data-glass-tempo=quick]{--glass-swap-time:.25s;--glass-swap-ease:cubic-bezier(0.23,1,0.32,1);--glass-letter-time:.25s;--glass-letter-ease:cubic-bezier(0.23,1,0.32,1)}
[data-glass-tempo=default]{--glass-swap-time:.38s;--glass-swap-ease:cubic-bezier(.2,.8,.2,1);--glass-letter-time:.4s;--glass-letter-ease:ease-out}`;function da(o,e,l=.55){return e>0?Math.sign(o)*e*(1-1/(Math.abs(o)*l/e+1)):0}const Je=(o,e,l)=>o+(e-o)*l,W=(o,e=0,l=1)=>Math.max(e,Math.min(l,o)),Ct=(o,e,l)=>{const d=W((l-o)/(e-o));return d*d*(3-2*d)},wo=(o,e,l)=>[Je(o[0],e[0],l),Je(o[1],e[1],l),Je(o[2],e[2],l)],Wa=o=>`rgb(${Math.round(o[0]*255)} ${Math.round(o[1]*255)} ${Math.round(o[2]*255)})`,Xa=o=>!!o&&o!=="transparent"&&!/rgba\(.*,\s*0\)$/.test(o)&&!/\/\s*0\)$/.test(o);function $a(o){for(let e=o;e;e=e.parentElement){const l=getComputedStyle(e).backgroundColor;if(Xa(l))return l}return getComputedStyle(document.documentElement).colorScheme.includes("dark")?"black":"white"}const Lo=120,fa=["uDrops[0]","uDrops[1]","uDrops[2]","uDrops[3]"],_a=`#version 300 es
in vec2 a;
void main() { gl_Position = vec4(a, 0.0, 1.0); }
`,Ga=`#version 300 es
precision highp float;
uniform vec2 uSize, uCenter, uHalf, uLightDir;
uniform float uUnit, uDevicePx, uRadius, uBevel, uBodyX, uBand, uFieldRadius;
// The body's four corners, where they differ (GlassLens.corners): top left, top right, bottom
// right, bottom left. uCorners is their radius, uFieldCorners the radius the bend follows at each
// (as uRadius and uFieldRadius, which all four equal on every other glass).
uniform vec4 uCorners, uFieldCorners;
uniform vec3 uDrop;
// More droplets (GlassLens.droplets), four at most: centre, radius, bridge softness.
uniform vec4 uDrops[4];
uniform float uDropCount;
uniform vec4 uBlob;
uniform vec2 uBlobShape, uBlobNeck, uBlobFade;
uniform float uRim, uCaustic, uInner, uTopRefl, uTopBase, uRimWidth, uFresnel;
uniform float uShadow, uShadowSoft, uShadowOffset, uShadowFlush;
uniform float uLightMix, uEdgeClear;
uniform vec3 uSurface, uColor, uBorder;
uniform float uBorderWidth, uBorderAlpha;
// An outline (GlassLens.outline): its colour and opacity, and its width.
uniform vec4 uOutline;
uniform float uOutlineWidth;
uniform sampler2D uBack, uFront;
uniform float uTextured, uRefract, uMag, uDisp, uBlurCenter, uBlurEdge, uBlurShift, uFrost, uFrostBlur, uFrostMix;
uniform float uFrostEdge, uSaturation, uBendCurve, uEdgeBand;
uniform vec2 uRadial;
uniform vec4 uBezel;
uniform float uBezelShine;
uniform vec4 uGlow;
uniform vec2 uGlowHalo;
uniform float uGlowBlob;
uniform vec4 uLight;
uniform vec4 uBlobMat;
uniform vec4 uBlobLine;
uniform vec4 uBlobLook;
// The frost of large glass, worked out beforehand at a fraction of the size (FROST_PASS in the
// engine). uFrostPass.x: 0 = no such picture, the frost is worked out here as ever; 1 = this draw
// is that picture; 2 = this draw reads it. Then how many pixels one of its texels covers each
// way, and 1 / (that x the picture's size), to find a pixel in it.
uniform sampler2D uFrostPic;
uniform vec4 uFrostPass;
// How many halvings smaller the picture of the page was painted (BACK_SKIP in the engine): its
// mip levels are read that many lower.
uniform float uBackSkip;
uniform float uCssPx;
uniform sampler2D uAround;
uniform vec4 uAroundBox;
uniform float uAroundScale, uReach;
uniform vec4 uMirror, uSeen;
uniform vec2 uBounce;
uniform float uFall, uSoft;
uniform vec2 uUnder;
// The glass this one melts into (COHESION), up to four, in this glass's design units. uNear: centre
// (from the lens centre) and half size. uNearShape: corner radius, the radius its bend follows (as
// uFieldRadius), the bridge's softness, bevel. What the two share across the bridge: uNearTint
// (tint colour and how much of it covers clear glass, or the colour of tinted glass), uNearLine
// (rim line colour and opacity), uNearLook (bend, 1 = clear, rim line width, cursor light angle),
// uNearShade (shadow, its softness and offset, its design unit in this glass's), uNearMirror (as
// uMirror.z, uReach and uSoft, and how much it mirrors, × this glass's) and the light of a press,
// uNearGlow and uNearLight (as uGlow and uLight).
// uNearPair: 1 = that glass's canvas lies over this one's; how joined the two are (0 = apart, 1 =
// the bridge between them has some body: the light of a press on either fills both).
uniform float uNearCount;
uniform vec4 uNear[4], uNearShape[4], uNearTint[4], uNearLine[4], uNearLook[4], uNearShade[4], uNearMirror[4], uNearGlow[4], uNearLight[4];
uniform vec2 uNearPair[4];
// How far the light of a press runs into the glass it reaches before it has faded (× its half height).
uniform float uNearFade;
out vec4 outColor;

// design units -> texture uv (textures are uploaded flipped: top row at v = 1)
vec2 toUv(vec2 d) {
  vec2 q = d * uUnit;
  return clamp(vec2(q.x / uSize.x, 1.0 - q.y / uSize.y), vec2(0.0005), vec2(0.9995));
}
vec3 backdrop(vec2 st, float lod) {
  vec4 c = textureLod(uBack, st, max(lod - uBackSkip, 0.0));
  return c.rgb + (1.0 - c.a) * uSurface;
}
// What surrounds the glass (GlassLens.reflection), at a point of the canvas in design units and
// blurred over spread. Where the picture is empty, or there is none, it is the surface colour.
vec3 around(vec2 d, float spread) {
  vec2 st = clamp((d - uAroundBox.xy) / uAroundBox.zw, vec2(0.002), vec2(0.998));
  vec4 c = textureLod(uAround, vec2(st.x, 1.0 - st.y), log2(max(spread * uAroundScale, 1.0)));
  return c.rgb + (1.0 - c.a) * uSurface;
}
// Frosted glass: the backdrop under a gaussian blur of deviation sigma (design units),
// gathered from 32 taps on a golden-angle spiral out to 2.5 deviations. Each tap reads a
// mip about as wide as the gap between taps, so the frost stays smooth while the backdrop moves.
vec3 frosted(vec2 p, float sigma) {
  float lod = max(log2(sigma * 0.8 * uUnit) - 0.5, 0.0);
  vec3 sum = vec3(0.0);
  float total = 0.0;
  for (int i = 0; i < 32; i++) {
    float f = float(i) + 0.5;
    float r = sqrt(f / 32.0) * 2.5 * sigma;
    float a = f * 2.39996323;
    float w = exp(-0.5 * r * r / (sigma * sigma));
    sum += backdrop(toUv(p + r * vec2(cos(a), sin(a))), lod) * w;
    total += w;
  }
  return sum / total;
}
// The sharp bend: the backdrop at p pushed by bend, its colours split slightly.
vec3 bent(vec2 p, vec2 bend, float split, float lod) {
  return vec3(
    backdrop(toUv(p + bend * (1.0 + split)), lod).r,
    backdrop(toUv(p + bend), lod).g,
    backdrop(toUv(p + bend * (1.0 - split)), lod).b);
}
float roundRect(vec2 p, vec2 b, float r) {
  vec2 q = abs(p) - b + r;
  return length(max(q, 0.0)) + min(max(q.x, q.y), 0.0) - r;
}
// The body: a rounded box with a radius of its own in each corner. (The four distances agree
// where the quadrants meet: away from a corner, a rounded box does not depend on its radius.)
float bodyRect(vec2 p, vec4 r) {
  return roundRect(p, uHalf, p.x < 0.0 ? (p.y < 0.0 ? r.x : r.w) : (p.y < 0.0 ? r.y : r.z));
}
float melt(float a, float b, float k) {
  float h = clamp(0.5 + 0.5 * (a - b) / k, 0.0, 1.0);
  return mix(a, b, h) - k * h * (1.0 - h);
}
// The glass shape: a pill body, smoothly unioned with a separating droplet.
float bodyShape(vec2 p) {
  float body = bodyRect(p - vec2(uBodyX, 0.0), uCorners);
  if (uDrop.y > 0.0) {
    float d = length(p - vec2(uDrop.x, 0.0)) - uDrop.y;
    float k = max(uDrop.z, 1e-3);
    float h = clamp(0.5 + 0.5 * (d - body) / k, 0.0, 1.0);
    body = mix(d, body, h) - k * h * (1.0 - h);
  }
  // A row of droplets: each melts into the body and the droplets before it, so they leave as a chain.
  for (int i = 0; i < 4; i++) {
    if (float(i) >= uDropCount) break;
    body = melt(length(p - uDrops[i].xy) - uDrops[i].z, body, max(uDrops[i].w, 1e-3));
  }
  return body;
}
// ...and with the optional second box (uBlobShape.y = its bridge softness, 0 = none).
float blobSoft(vec2 p) {
  float k = uBlobShape.y;
  if (uBlobNeck.y > 0.0) {
    float n = (p.x - uBlobNeck.x) / uBlobNeck.y;
    // A peaked falloff: as the softness drops, the bridge thins into a thread before it breaks.
    k *= exp(0.2 - sqrt(n * n + 0.04));
  }
  // On a small body the bridge belongs to the side that faces the second box: towards the far
  // edge the softness fades out (uBlobFade: how much, and how far in), or it raises a ridge there.
  if (uBlobFade.x > 0.0) {
    float back = smoothstep(-uHalf.y, -uHalf.y + 2.0 * uHalf.y * max(uBlobFade.y, 0.01), p.y * sign(uBlob.y));
    k *= mix(1.0, back, uBlobFade.x);
  }
  return max(k, 1e-3);
}
// The glass's own shape: the body, its droplet and its blob.
float selfShape(vec2 p) {
  float s = bodyShape(p);
  if (uBlobShape.y <= 0.0) return s;
  return melt(roundRect(p - uBlob.xy, uBlob.zw, uBlobShape.x), s, blobSoft(p));
}
// A glass this one melts into (COHESION): a rounded box.
float nearBox(int i, vec2 p) {
  return roundRect(p - uNear[i].xy, uNear[i].zw, uNearShape[i].x);
}
// The shape: its own, melted into every glass within reach.
float shape(vec2 p) {
  float s = selfShape(p);
  for (int i = 0; i < 4; i++) {
    if (float(i) >= uNearCount) break;
    s = melt(nearBox(i, p), s, max(uNearShape[i].z, 1e-3));
  }
  return s;
}
// What casts the drop shadow: the body alone once a blob has a glass of its own.
float caster(vec2 p) {
  return uBlobShape.y > 0.0 && uBlobLine.z > 0.5 ? bodyShape(p) : shape(p);
}
// The body with corners at least as round as the bend is deep (see uBand in main).
float field(vec2 p) {
  float f = bodyRect(p - vec2(uBodyX, 0.0), uFieldCorners);
  if (uBlobShape.y > 0.0) f = melt(roundRect(p - uBlob.xy, uBlob.zw, uBlobShape.x), f, blobSoft(p));
  for (int i = 0; i < 4; i++) {
    if (float(i) >= uNearCount) break;
    f = melt(roundRect(p - uNear[i].xy, uNear[i].zw, uNearShape[i].y), f, max(uNearShape[i].z, 1e-3));
  }
  return f;
}
// The reference darkens linear colour; on sRGB values the same factor is k^(1/2.2).
float dim(float k) { return pow(clamp(k, 0.0, 1.0), 1.0 / 2.2); }
vec3 dim(vec3 k) { return pow(clamp(k, 0.0, 1.0), vec3(1.0 / 2.2)); }
float height(vec2 p, float bevel) {
  float t = pow(clamp(-shape(p) / bevel, 0.0, 1.0), 1.0 / 1.4);
  return sqrt(1.0 - (1.0 - t) * (1.0 - t));
}
// Radial bend (the SVG card's): towards the centre, strongest at the rim, fading over the
// half size. uRadial is the full bend per axis (design units); uEdgeBand / 0.35 = bendDepth.
float radialRatio(float d) {
  return clamp(1.0 - abs(d) / (min(uHalf.x, uHalf.y) * uEdgeBand / 0.35), 0.0, 1.0);
}
// d = shape(q): the caller has it already.
vec2 radialBend(vec2 q, float d) {
  vec2 c = q - vec2(uBodyX, 0.0);
  float k = pow(radialRatio(d), uBendCurve) * smoothstep(1.5 * uCssPx, -0.5 * uCssPx, d);
  return -c / max(length(c), 1e-4) * k * uRadial;
}
// Frost after the bend: every tap is bent on its own, and taps outside the glass are left
// out (the SVG filter saw nothing beyond the card), so the rim keeps its colour.
vec3 frostedRadial(vec2 q, float dq, float sigma) {
  float lod = max(log2(sigma * 0.8 * uUnit) - 0.5, 0.0);
  vec3 sum = vec3(0.0);
  float total = 0.0;
  for (int i = 0; i < 32; i++) {
    float f = float(i) + 0.5;
    float r = sqrt(f / 32.0) * 2.5 * sigma;
    float a = f * 2.39996323;
    vec2 t = q + r * vec2(cos(a), sin(a));
    // One shape per tap: it masks the tap and bends it.
    float dt = shape(t);
    float w = exp(-0.5 * r * r / (sigma * sigma)) * step(dt, 0.0);
    sum += backdrop(toUv(uCenter + t + radialBend(t, dt)), lod) * w;
    total += w;
  }
  return total > 1e-4 ? sum / total : backdrop(toUv(uCenter + q + radialBend(q, dq)), lod);
}
// How much of the frost this deep in the glass is read from the picture (0 = worked out here).
// Within four of the picture's texels of the rim it is worked out in full: it changes too fast
// there for a smaller picture. The picture fades in over the inner half of that band.
float frostDeep(float d) {
  if (uFrostPass.x < 1.5) return 0.0;
  float band = 4.0 * uFrostPass.y * uDevicePx;
  return 1.0 - smoothstep(-band, -0.5 * band, d);
}
vec3 frostPicture() {
  return texture(uFrostPic, gl_FragCoord.xy * uFrostPass.zw).rgb;
}

void main() {
  // The frost's own pass draws one texel for every uFrostPass.y pixels each way, and a little
  // past the rim, so that a pixel on the rim finds its neighbours in the picture.
  bool pre = uFrostPass.x > 0.5 && uFrostPass.x < 1.5;
  vec2 fc = pre ? gl_FragCoord.xy * uFrostPass.y : gl_FragCoord.xy;
  float frostReach = pre ? 1.0 + 2.0 * uFrostPass.y * uDevicePx : 1.0;
  vec2 px = vec2(fc.x, uSize.y - fc.y);
  vec2 local = px / uUnit - uCenter;
  float dist = shape(local);

  // Melted into other glass (COHESION), both canvases draw one body: each its own side of the line
  // where the two glasses are as near (side: how much nearer the nearest neighbour is here). What
  // the look depends on is shared across the bridge: a neighbour takes r / (1 + Σ r) of it, none
  // deep in this glass, half on that line, all of it deep in its own glass. Both canvases work out
  // the same values on the line, so it does not show. Without neighbours, each is this glass's own.
  float side = -1.0;
  float share = 1.0;
  float mine = dist;
  float nearTotal = 1.0;
  float nearT[4] = float[4](0.0, 0.0, 0.0, 0.0);
  float nearD[4] = float[4](0.0, 0.0, 0.0, 0.0);
  float scale = 1.0;
  float bevel = uBevel;
  float refract = uRefract;
  float blurShift = uBlurShift;
  float shadowAmount = uShadow;
  float shadowSoft = uShadowSoft;
  float shadowOffset = uShadowOffset;
  float ny = local.y / uHalf.y;
  float nx = (local.x - uBodyX) / uHalf.x;
  float ly = local.y;
  vec2 lightDir = uLightDir;
  vec3 lineColor = uBorder;
  float lineAlpha = step(1e-4, uBorderWidth) * uBorderAlpha;
  float lineWidth = uBorderWidth;
  vec3 mirrorShape = vec3(uMirror.z, uReach, uSoft);
  float glowNear = 0.0;
  float lightNear = 0.0;
  float ownLight = 1.0;
  if (uNearCount > 0.0) {
    mine = selfShape(local);
    float nearest = 1e9;
    float sumScale = 1.0;
    float sumBevel = uBevel;
    float sumRefract = uRefract;
    vec3 sumShadow = vec3(uShadow, uShadowSoft, uShadowOffset);
    vec3 sumPlace = vec3(ny, nx, ly);
    vec2 sumDir = uLightDir;
    vec3 sumLine = uBorder * lineAlpha;
    float sumAlpha = lineAlpha;
    float sumWidth = uBorderWidth * lineAlpha;
    vec3 sumMirror = mirrorShape;
    float apartAll = 0.0;
    float glowJoined = 0.0;
    float lightJoined = 0.0;
    for (int i = 0; i < 4; i++) {
      if (float(i) >= uNearCount) break;
      float d = nearBox(i, local);
      nearD[i] = d;
      nearest = min(nearest, d);
      // How far this point has gone over to the neighbour: 0 to 1 across the bridge's softness.
      float t = clamp(0.5 + (mine - d) / max(uNearShape[i].z, 1e-3), 0.0, 1.0);
      nearT[i] = t;
      float r = t / max(1.0 - t, 1e-4);
      nearTotal += r;
      vec4 n = uNear[i];
      sumScale += r * uNearShade[i].w;
      sumBevel += r * uNearShape[i].w;
      sumRefract += r * uNearLook[i].x;
      sumShadow += r * uNearShade[i].xyz;
      sumPlace += r * vec3((local.y - n.y) / n.w, (local.x - n.x) / n.z, local.y - n.y);
      sumDir += r * vec2(cos(uNearLook[i].w), sin(uNearLook[i].w));
      float a = uNearLine[i].w;
      sumLine += r * a * uNearLine[i].rgb;
      sumAlpha += r * a;
      sumWidth += r * a * uNearLook[i].z;
      sumMirror += r * uNearMirror[i].xyz;
      // The light of a press on either glass: shared like the rest while they are apart, and all of
      // it everywhere once they are joined, so it runs on through the whole body.
      // ...fading as it goes deeper into this glass from the line between them, as a reflection would.
      float join = uNearPair[i].y * exp(-max(d - mine, 0.0) / max(uHalf.y * uNearFade, 0.5));
      float apart = r * (1.0 - join);
      apartAll += apart;
      vec2 gd = (local - uNearGlow[i].xy) / max(uNearGlow[i].z, 1.0);
      float glow = uNearGlow[i].w * exp(-dot(gd, gd));
      float light = uNearLight[i].w * max(1.0 - length(local - uNearLight[i].xy) / max(uNearLight[i].z, 1e-3), 0.0);
      glowNear += apart * glow;
      lightNear += apart * light;
      glowJoined += join * glow;
      lightJoined += join * light;
    }
    side = mine - nearest;
    share = clamp(0.5 - side / (4.0 * uDevicePx), 0.0, 1.0);
    // Lengths built into the look (in design units) follow the shared design unit.
    scale = sumScale / nearTotal;
    bevel = sumBevel / nearTotal;
    refract = sumRefract / nearTotal;
    blurShift = uBlurShift + log2(max(scale, 1e-3));
    shadowAmount = sumShadow.x / nearTotal;
    shadowSoft = sumShadow.y / nearTotal;
    shadowOffset = sumShadow.z / nearTotal;
    ny = sumPlace.x / nearTotal;
    nx = sumPlace.y / nearTotal;
    ly = sumPlace.z / nearTotal;
    if (dot(sumDir, sumDir) > 1e-6) lightDir = normalize(sumDir);
    lineAlpha = sumAlpha / nearTotal;
    if (sumAlpha > 1e-4) {
      lineColor = sumLine / sumAlpha;
      lineWidth = sumWidth / sumAlpha;
    }
    mirrorShape = sumMirror / nearTotal;
    glowNear = glowNear / nearTotal + glowJoined;
    lightNear = lightNear / nearTotal + lightJoined;
    ownLight = 1.0 - apartAll / nearTotal;
  }

  // Drop shadow: tight + ambient, kept near the glass, faded before the canvas edge.
  float vFade = smoothstep(-0.1, 0.9, ny) * 0.92 + 0.08;
  // (uShadowFlush: the shadow is whole from the edge on, with no lighter band between it and the glass.)
  float outside = mix(smoothstep(-4.0 * scale, 14.0 * scale, dist), 1.0, uShadowFlush);
  float near = 1.0 - smoothstep(-6.0 * scale, shadowSoft, caster(local - vec2(0.0, shadowOffset)));
  float far = 1.0 - smoothstep(-10.0 * scale, shadowSoft * 1.5, caster(local - vec2(0.0, shadowOffset * 1.6)));
  float border = min(min(px.x, px.y), min(uSize.x - px.x, uSize.y - px.y));
  float sh = clamp((near + far) * shadowAmount * vFade * outside, 0.0, 0.85) * smoothstep(0.0, 14.0, border);
  vec4 outsideCol = vec4(0.0, 0.0, 0.0, 1.0 - dim(1.0 - sh));

  // Glow (see below): its strength here. It stays inside the glass unless a halo is asked for
  // (uGlowHalo: 1 = around the body, 2 = around the blob; and how much).
  float glowAt = 0.0;
  if (uGlow.w > 0.0) {
    vec2 gd = (local - uGlow.xy) / max(uGlow.z, 1.0);
    glowAt = uGlow.w * exp(-dot(gd, gd));
    if (uGlowHalo.x > 0.5) {
      // Past that edge it brightens the page the same way: the page's own colour at its
      // brightest, laid over just thick enough to lift the surface colour to L^(1 / (1 + halo)).
      float edgeDist = uGlowHalo.x > 1.5 ? roundRect(local - uBlob.xy, uBlob.zw, uBlobShape.x) : bodyRect(local - vec2(uBodyX, 0.0), uCorners);
      float halo = glowAt * uGlowHalo.y * exp(-max(edgeDist, 0.0) / 28.0) * smoothstep(0.0, 14.0, border);
      float pageL = max(dot(uSurface, vec3(0.2126, 0.7152, 0.0722)), 1e-4);
      float pageMax = max(max(uSurface.r, uSurface.g), uSurface.b);
      float cover = clamp((pow(pageL, 1.0 / (1.0 + halo)) / pageL - 1.0) * pageMax / max(1.0 - pageMax, 1e-3), 0.0, 1.0);
      outsideCol = vec4(uSurface / max(pageMax, 1e-3) * cover, cover + outsideCol.a * (1.0 - cover));
    }
  }

  // Outside the glass the shadow (and the halo) is the whole pixel: about half of every canvas
  // stops here, before the bevel, the bend and the light are worked out.
  float aa = max(fwidth(dist), 1e-4);
  float mask = 1.0 - smoothstep(-aa, aa, dist);
  // Past the line, the neighbour's own canvas draws the body: here only this glass's share of the
  // shadow the two cast together. Along the line the two canvases cross-fade over a few px: the
  // one beneath draws its glass a little past the line, and the one above fades in over it, so
  // what little the two pictures differ by (each blurs its own picture of the page) does not show
  // as a line. cover: how much of the glass this canvas draws here.
  float cover = 1.0;
  if (uNearCount > 0.0) {
    outsideCol *= share;
    float fade = 4.0 * uCssPx;
    for (int i = 0; i < 4; i++) {
      if (float(i) >= uNearCount) break;
      float s = mine - nearD[i];
      if (uNearPair[i].x > 0.5) cover *= step(s, fade + 2.0 * uDevicePx);
      else cover *= smoothstep(fade, -fade, s);
    }
    if (cover <= 0.0 && !pre) {
      outColor = outsideCol * (1.0 - mask);
      return;
    }
  }
  if (mask <= 0.0 && !pre) {
    outColor = outsideCol;
    return;
  }

  // The lighting belongs to the body. A melted blob takes none of it (no reflection, inner
  // shading, rim light or caustic): its face stays flat, and the light fades out where it begins.
  float lit = 1.0;
  if (uBlobShape.y > 0.0) lit = 1.0 - smoothstep(-2.0, 8.0, bodyRect(local - vec2(uBodyX, 0.0), uCorners));
  // A blob with a glass of its own: its tint, frost and bend take over where the light leaves.
  float own = (1.0 - lit) * uBlobLine.z;
  float frostCover = mix(uFrost, uBlobMat.x, own);
  float frostBlur = mix(uFrostBlur, uBlobMat.y, own);
  float bendCurve = mix(uBendCurve, uBlobMat.z, own);
  float edgeBand = mix(uEdgeBand, uBlobMat.w, own);

  // Surface normal from the bevel height field.
  float e = 1.25 * scale;
  float h = height(local, bevel);
  vec2 grad = vec2(height(local + vec2(e, 0.0), bevel) - h, height(local + vec2(0.0, e), bevel) - h) / e;
  vec3 normal = normalize(vec3(-grad * 42.0 * scale, 1.0));
  float depth = clamp(1.0 - h, 0.0, 1.0);
  float edge = 1.0 - smoothstep(0.0, bevel * edgeBand, -dist);
  vec2 dir = normalize(vec2(shape(local + vec2(e, 0.0)) - dist, shape(local + vec2(0.0, e)) - dist) + 1e-6);

  vec3 glass;
  if (uTextured > 0.5 && uBezel.x > 0.0) {
    // Bezel bend (Glisse's optics, MIT). uBezel: the bevel's width, the pull at the very edge
    // (design units), the zoom, and how far apart the colours are read along the pull.
    // The way in from the rim turns smoothly round each corner: that of a shape whose corners
    // are at least as round as the bevel is wide (the field; see uFieldRadius).
    float fd = field(local);
    vec2 way = normalize(vec2(field(local + vec2(e, 0.0)) - fd, field(local + vec2(0.0, e)) - fd) + 1e-6);
    float x = clamp(-dist / uBezel.x, 0.0, 1.0);
    float pull = uBezel.y * (1.0 - sqrt((2.0 - x) * x));
    vec2 middle = uCenter + vec2(uBodyX, 0.0);
    vec2 base = middle + (local - vec2(uBodyX, 0.0)) / uBezel.z - way * pull;
    vec2 spread = way * pull * uBezel.w;
    // (Read apart by under a fifth of a device px, the colours are one reading.)
    bool split = dot(spread, spread) * uUnit * uUnit >= 0.04;
    if (frostBlur > 0.0 && dist < frostReach) {
      // Frosted: each colour gathers its own patch, where the weight of its readings lies.
      // (Deep in large glass it is read from the frost's own picture, as on every other bend.)
      float deep = frostDeep(dist);
      vec3 frost = deep > 0.0 ? frostPicture() : vec3(0.0);
      if (deep < 1.0) {
        vec3 here = split
          ? vec3(frosted(base + spread * 0.7778, frostBlur).r, frosted(base, frostBlur).g, frosted(base - spread * 0.7778, frostBlur).b)
          : frosted(base, frostBlur);
        frost = mix(here, frost, deep);
      }
      if (pre) {
        outColor = vec4(frost, 1.0);
        return;
      }
      glass = frost;
    } else if (split) {
      // Seven readings along the bend: red weighted to the far end, blue to the near, green
      // between, each as soft as the readings are apart, so the colours run into each other.
      float wide = max(log2(max(length(spread) * uUnit / 3.0, 1.0)), 0.0);
      vec3 a = backdrop(toUv(base + spread), wide);
      vec3 b = backdrop(toUv(base + spread * 0.6667), wide);
      vec3 c = backdrop(toUv(base + spread * 0.3333), wide);
      vec3 d = backdrop(toUv(base), wide);
      vec3 f = backdrop(toUv(base - spread * 0.3333), wide);
      vec3 g = backdrop(toUv(base - spread * 0.6667), wide);
      vec3 k = backdrop(toUv(base - spread), wide);
      glass = vec3(
        (a.r + b.r * 0.6667 + c.r * 0.3333) * 0.5,
        (b.g * 0.3333 + c.g * 0.6667 + d.g + f.g * 0.6667 + g.g * 0.3333) / 3.0,
        (f.b * 0.3333 + g.b * 0.6667 + k.b) * 0.5);
    } else {
      glass = backdrop(toUv(base), 0.0);
    }
    if (uSaturation != 1.0) glass = max(mix(vec3(dot(glass, vec3(0.2126, 0.7152, 0.0722))), glass, uSaturation), 0.0);
  } else if (uTextured > 0.5 && (uRadial.x > 0.0 || uRadial.y > 0.0)) {
    // Radial bend, then frost: the old SVG card's rim.
    float ratio = radialRatio(dist);
    float sharpLod = max(uBlurShift, 0.0);
    if (uFrostBlur > 0.0 && dist < frostReach) {
      float deep = frostDeep(dist);
      vec3 frost = deep > 0.0 ? frostPicture() : vec3(0.0);
      if (deep < 1.0) frost = mix(frostedRadial(local, dist, uFrostBlur * mix(1.0, uFrostEdge, pow(ratio, 1.3))), frost, deep);
      if (pre) {
        outColor = vec4(frost, 1.0);
        return;
      }
      glass = uFrostMix < 1.0 ? mix(bent(uCenter + local, radialBend(local, dist), uDisp * 0.35, sharpLod), frost, uFrostMix) : frost;
    } else {
      glass = bent(uCenter + local, radialBend(local, dist), uDisp * 0.35, sharpLod);
    }
    if (uSaturation != 1.0) glass = max(mix(vec3(dot(glass, vec3(0.2126, 0.7152, 0.0722))), glass, uSaturation), 0.0);
  } else if (uTextured > 0.5) {
    // Refraction: magnify the middle, bend inwards at the rim, split colours slightly.
    // A lens with square corners (uBand > 0) bends deeper than its corner radius. The
    // bend then follows a shape whose corners are at least that round: on the real
    // shape its direction would break along the diagonals. Mask and light keep the real shape.
    float bendEdge = edge;
    vec2 bendDir = dir;
    if (uBand > 0.0) {
      float fd = field(local);
      bendDir = normalize(vec2(field(local + vec2(e, 0.0)) - fd, field(local + vec2(0.0, e)) - fd) + 1e-6);
      bendEdge = 1.0 - smoothstep(0.0, uBand, -fd);
    }
    vec2 magnified = local / (uMag * h + 1.0);
    vec2 bend = -bendDir * refract * pow(bendEdge, bendCurve);
    float split = uDisp * 0.35 * (1.0 - own);
    float lod = max(mix(uBlurCenter, uBlurEdge, pow(bendEdge, 1.3)) + blurShift, 0.0);
    vec2 at = uCenter + magnified;
    if (frostBlur > 0.0 && dist < frostReach) {
      // Frosted (inside the glass only: outside, nothing of it shows). The frost hides the
      // colour split, so one bent point is enough; uFrostMix lets the sharp bend show through.
      float deep = frostDeep(dist);
      vec3 frost = deep > 0.0 ? frostPicture() : vec3(0.0);
      if (deep < 1.0) frost = mix(frosted(at + bend, frostBlur * mix(1.0, uFrostEdge, pow(bendEdge, 1.3))), frost, deep);
      if (pre) {
        outColor = vec4(frost, 1.0);
        return;
      }
      glass = uFrostMix < 1.0 ? mix(bent(at, bend, split, lod), frost, uFrostMix) : frost;
    } else {
      glass = bent(at, bend, split, lod);
    }
    // Vibrancy: what shows through, more (or less) saturated; a blob's own glass has its own.
    float vivid = mix(uSaturation, uBlobLook.w, own);
    if (vivid != 1.0) glass = max(mix(vec3(dot(glass, vec3(0.2126, 0.7152, 0.0722))), glass, vivid), 0.0);
  } else {
    // Tinted glass: its own colour in the middle, thinning towards the rim.
    glass = mix(uSurface, uColor, 1.0 - edge * uEdgeClear);
  }

  // (The frost's own pass ends here: where there is no frost, its picture is empty.)
  if (pre) {
    outColor = vec4(0.0);
    return;
  }

  // Top reflection.
  float top = ((1.0 - smoothstep(-0.05, 0.75, ny)) * (1.0 - nx * 0.12) * uTopRefl * 0.6 + uTopBase) * lit;
  vec3 topDim = dim(1.0 - vec3(1.0, 1.0, 0.72) * top);
  glass *= topDim;
  vec3 seenThrough = glass;

  // Frosted resting state: a still lens is the flat highlight colour.
  glass = mix(glass, mix(uColor, uBlobLook.rgb, own), frostCover * step(0.5, uTextured));
  // Melted into a neighbour (COHESION), the glass turns into that one's tint or colour across the
  // bridge. Clear glass beside tinted turns all the way by the line, for the tinted side cannot
  // draw what lies behind: that one keeps its own look, and the clear side meets it there.
  float mirrorShare = 1.0;
  if (uNearCount > 0.0) {
    vec3 sumLook = glass;
    float sumW = 1.0;
    float sumMirrors = 1.0;
    for (int i = 0; i < 4; i++) {
      if (float(i) >= uNearCount) break;
      bool clearNear = uNearLook[i].y > 0.5;
      float t = clearNear == (uTextured > 0.5) ? nearT[i] : (clearNear ? 0.0 : min(1.0, 2.0 * nearT[i]));
      float w = t / max(1.0 - t, 1e-4);
      vec3 look = clearNear ? mix(seenThrough, uNearTint[i].rgb, uNearTint[i].a) : mix(uSurface, uNearTint[i].rgb, 1.0 - edge * uEdgeClear) * topDim;
      sumLook += w * look;
      sumW += w;
      sumMirrors += w * uNearMirror[i].w;
    }
    glass = sumLook / sumW;
    // What it mirrors is shared the same way: towards tinted glass, which mirrors nothing, it fades
    // out. Each canvas mirrors its own picture of the surroundings, so the mirror fades out across
    // the bridge too, to nothing on the line: the middle of one body mirrors nothing anyway.
    mirrorShare = sumMirrors / sumW;
    for (int i = 0; i < 4; i++) {
      if (float(i) >= uNearCount) break;
      mirrorShare *= 1.0 - 4.0 * nearT[i] * (1.0 - nearT[i]);
    }
  }

  // Inner shading: just inside the rim, a wide band on the left, a deep ring.
  float up = clamp(-dir.y, 0.0, 1.0);
  float right = clamp(dir.x, 0.0, 1.0);
  float left = clamp(-dir.x, 0.0, 1.0);
  float down = clamp(dir.y, 0.0, 1.0);
  float inner = uInner * lit;
  float innerBand = smoothstep(bevel * -0.19, bevel * -0.024, dist);
  glass *= dim(1.0 - innerBand * (up + left * 0.6 + right * 0.3 + down * 0.15) * inner * 2.2);
  float deepBand = smoothstep(bevel * -0.73, bevel * -0.13, dist);
  glass *= dim(1.0 - deepBand * left * inner * 2.0);
  float hx = (dist + bevel * 0.45) / (bevel * 0.26);
  float ring = exp(-hx * hx);
  glass *= dim(1.0 - ring * (right * 0.9 + up * 0.5 + left * 0.4 + down * 0.3) * inner * 1.5);

  // Rim light + fresnel; leans a little towards the cursor when there is one.
  float fresnel = pow(clamp(1.0 - normal.z, 0.0, 1.0), 6.0);
  float rimW = max(uDevicePx * 1.1, scale) * uRimWidth;
  float rimLine = 1.0 - smoothstep(0.0, rimW * 1.6, abs(dist + rimW * 1.8));
  float fall = exp(-(ly / (30.0 * scale)) * (ly / (30.0 * scale)));
  float studio = right * right * fall * 0.9 + down * down * 0.2 + left * left * 0.55;
  float lightCos = dot(dir, lightDir);
  float facing = clamp(lightCos, 0.0, 1.0);
  float away = clamp(-lightCos, 0.0, 1.0);
  float aimed = facing * facing * 0.9 + away * away * 0.55;
  float lean = uLightMix * 0.4;
  float rimDir = mix(studio, aimed, lean);
  float front = mix(right, facing, lean);
  float back = mix(left, away, lean);
  // What this point of the glass mirrors. The bevel is a curved mirror: its very edge looks far
  // out, the way the rim faces there, and the look shortens with depth, down to nothing at the
  // band's inner end (uMirror.z). So a neighbour's picture is squeezed into the rim, deepest
  // where it is nearest and thinner as the rim turns away from it: a crescent on a round glass,
  // on a pill a band that tapers round the ends. Each point gathers a soft patch of the
  // surroundings (uSoft wide) at three places along its look, so the picture has no hard edge.
  // What the glass lies on is gathered the same way on the rim's inner side, as far in as the
  // look goes out (no further than the glass's shorter half): the mirror shows what differs from
  // that, so a picture the glass lies on is not taken for a neighbour. It counts once it differs
  // from the page's surface by more than a neighbour's colour can reach in through those soft
  // patches (uUnder: from where, and where in full): on a plain page it is the surface itself.
  float into = clamp(-dist / mirrorShape.x, 0.0, 1.0);
  float look = mirrorShape.y * (1.0 - into);
  vec2 rimAt = uCenter + local - dir * dist;
  vec2 across = vec2(-dir.y, dir.x) * mirrorShape.z * 0.7;
  bool mirrors = uMirror.x + uMirror.y > 0.0 && into < 1.0;
  float inside = min(uHalf.x, uHalf.y);
  vec3 seen = vec3(0.0);
  vec3 under = mirrors ? vec3(0.0) : uSurface;
  for (int i = 0; i < 3; i++) {
    float ahead = look * (0.4 + 0.3 * float(i));
    vec2 at = rimAt + dir * ahead;
    seen += (around(at, mirrorShape.z) * 0.4 + around(at + across, mirrorShape.z) * 0.3 + around(at - across, mirrorShape.z) * 0.3) * uSeen[i];
    if (mirrors) {
      vec2 below = rimAt - dir * min(ahead, inside);
      under += (around(below, mirrorShape.z) * 0.4 + around(below + across, mirrorShape.z) * 0.3 + around(below - across, mirrorShape.z) * 0.3) * uSeen[i];
    }
  }
  vec3 lies = abs(under - uSurface);
  under = mix(uSurface, under, smoothstep(uUnder.x, uUnder.y, max(max(lies.r, lies.g), lies.b)));
  // The light is white where it lands; the far side and the bottom are lit by what bounces back
  // from the surroundings, and take their colour (white from anything dark or grey).
  float seenMax = max(max(seen.r, seen.g), seen.b);
  vec3 bounce = mix(vec3(1.0), seen / max(seenMax, 1e-3), smoothstep(0.08, 0.5, seenMax) * uBounce.y);
  vec3 rimCol = mix(vec3(1.0), bounce, down * 0.6);
  rimCol = mix(rimCol, bounce * uBounce.x, back * 0.85);
  glass += rimCol * (rimLine * rimDir * uRim + fresnel * front * uFresnel * step(0.001, uRim)) * lit;

  // Reflection: the rim mirrors what differs from what the glass lies on (the page's surface, or
  // the picture under it). A neighbour of another colour shows on the rim that faces it; a darker
  // one dims it a little. What lies under the glass itself shows through it and is mirrored
  // nowhere: the tint covers the glass to its edge.
  // (uMirror: on the line, in the band inside it, that band's depth, the dimming. uSeen.w: the gain.)
  // much: how far what is seen differs from what is under; hue: that difference at full strength.
  vec3 differs = (seen - under) * uSeen.w;
  float much = max(max(abs(differs.r), abs(differs.g)), abs(differs.b));
  vec3 hue = differs / max(much, 1e-4);
  much = min(much, 1.0);
  // On the rim it is the rim light's own line, no thicker; the band begins inside that line.
  float band = pow(1.0 - into, uFall) * uMirror.y * smoothstep(0.0, rimW * 1.8, -dist);
  float mirror = min(lit * max(rimLine * uMirror.x, band), 1.0) * much * mirrorShare;
  // What it lacks of the colour under the glass is taken out of the glass; then the glass is
  // lifted towards the neighbour's colour: dark glass mirrors it on any page.
  glass *= 1.0 - max(-hue, 0.0) * mirror * uMirror.w;
  glass += max(clamp(under + hue, 0.0, 1.0) - glass, 0.0) * mirror;

  // Glow: light let in at one point, fading smoothly with distance. It brightens whatever glass
  // is near, evenly from the middle to the rim, a melted blob included (the halo is above),
  // unless the light is kept to the body (uGlowBlob: how much of it the blob takes).
  // Melted, the light of a press on a neighbour runs on into this side of the bridge.
  float glassL = max(dot(glass, vec3(0.2126, 0.7152, 0.0722)), 1e-4);
  float glowHere = glowAt * mix(uGlowBlob, 1.0, lit);
  if (uNearCount > 0.0) glowHere = glowHere * ownLight + glowNear;
  glass *= pow(glassL, 1.0 / (1.0 + glowHere)) / glassL;

  // Pointer light (LIGHT): white laid over the glass, strongest where the press landed and falling
  // off evenly to nothing at its radius. (uLight: its centre, its radius, how white.)
  float white = uLight.w > 0.0 ? uLight.w * max(1.0 - length(local - uLight.xy) / max(uLight.z, 1e-3), 0.0) : 0.0;
  if (uNearCount > 0.0) white = white * ownLight + lightNear;
  if (white > 0.0) glass = mix(glass, vec3(1.0), min(white, 1.0));

  // Caustic: warm light gathering inside the bottom edge.
  glass += vec3(1.0, 0.92, 0.86) * smoothstep(0.72, 0.98, depth) * down * uCaustic * lit;

  // Bordered body (outline buttons): a flat line just inside the edge.
  glass = mix(glass, lineColor, smoothstep(-lineWidth - aa, -lineWidth + aa, dist) * lineAlpha);
  // An outline on the very edge, over that line: what is left of the line shows just inside it.
  if (uOutlineWidth > 0.0) glass = mix(glass, uOutline.rgb, smoothstep(-uOutlineWidth - aa, -uOutlineWidth + aa, dist) * uOutline.a);
  // The light on a bezel's rim (Glisse's, as iOS draws it): a line brightest at the very edge
  // and gone 1.22px in, slightly bowed. A light from the upper left lights the left side and the
  // top, its echo the right side and the bottom; it fades out over the corners between and is a
  // little wider on the two it faces.
  if (uBezelShine > 0.0) {
    float toLight = abs(dir.x + dir.y);
    float along = max(-dist, 0.0) / (1.22 * uCssPx * sqrt(max(1.0, toLight)));
    if (along < 1.0) glass = mix(glass, vec3(1.0), uBezelShine * pow(min(1.0, toLight), 1.5) * (1.0 - pow(along, 1.5)));
  }
  // ...and the line of a blob with its own glass, in its own shade.
  glass = mix(glass, vec3(uBlobLine.w), smoothstep(-uBlobLine.x - aa, -uBlobLine.x + aa, dist) * uBlobLine.y * own);
  vec4 col = mix(outsideCol, vec4(clamp(glass, 0.0, 1.0), 1.0), mask * cover);
  // Front layer (selected labels) sits on the frosted pill and fades as the lens clears.
  vec4 fg = texture(uFront, gl_FragCoord.xy / uSize) * mask * cover * uFrost * step(0.5, uTextured);
  outColor = fg + col * (1.0 - fg.a);
}
`;function Ha(){const o=document.createElement("canvas"),e=o.getContext("webgl2",{alpha:!0,premultipliedAlpha:!0,antialias:!1});if(!e)return null;const l=(t,a)=>{const r=e.createShader(t);return r?(e.shaderSource(r,a),e.compileShader(r),r):null},d=l(e.VERTEX_SHADER,_a),h=l(e.FRAGMENT_SHADER,Ga),f=e.createProgram();if(!d||!h||!f)return null;if(e.attachShader(f,d),e.attachShader(f,h),e.linkProgram(f),!e.getProgramParameter(f,e.LINK_STATUS)){for(const t of[d,h])e.getShaderParameter(t,e.COMPILE_STATUS)||console.warn("[liquid-glass] shader failed to compile",e.getShaderInfoLog(t));return null}e.useProgram(f),e.bindBuffer(e.ARRAY_BUFFER,e.createBuffer()),e.bufferData(e.ARRAY_BUFFER,new Float32Array([-1,-1,3,-1,-1,3]),e.STATIC_DRAW);const b=e.getAttribLocation(f,"a");e.enableVertexAttribArray(b),e.vertexAttribPointer(b,2,e.FLOAT,!1,0,0);const v=()=>{const t=document.createElement("canvas");return{canvas:t,ctx:t.getContext("2d")}},C=t=>{e.texParameteri(e.TEXTURE_2D,e.TEXTURE_WRAP_S,e.CLAMP_TO_EDGE),e.texParameteri(e.TEXTURE_2D,e.TEXTURE_WRAP_T,e.CLAMP_TO_EDGE),e.texParameteri(e.TEXTURE_2D,e.TEXTURE_MAG_FILTER,e.LINEAR),e.texParameteri(e.TEXTURE_2D,e.TEXTURE_MIN_FILTER,t?e.LINEAR_MIPMAP_LINEAR:e.LINEAR)},y=t=>{const a=e.createTexture();return e.bindTexture(e.TEXTURE_2D,a),e.texImage2D(e.TEXTURE_2D,0,e.RGBA,1,1,0,e.RGBA,e.UNSIGNED_BYTE,new Uint8Array(4)),C(t),t&&e.generateMipmap(e.TEXTURE_2D),a},p=v(),m=(t,a,r,i)=>{const s=a.width,n=a.height;if(!t.tex||t.w!==s||t.h!==n?(t.tex&&e.deleteTexture(t.tex),t.tex=e.createTexture(),e.bindTexture(e.TEXTURE_2D,t.tex),C(r),e.texStorage2D(e.TEXTURE_2D,r?Math.floor(Math.log2(Math.max(s,n)))+1:1,e.RGBA8,s,n),t.w=s,t.h=n,i=null):e.bindTexture(e.TEXTURE_2D,t.tex),i&&p.ctx){const c=Math.min(s,Math.max(p.canvas.width,i.w)),g=Math.min(n,Math.max(p.canvas.height,i.h));(p.canvas.width!==c||p.canvas.height!==g)&&(p.canvas.width=c,p.canvas.height=g),i={x:Math.min(i.x,s-c),y:Math.min(i.y,n-g),w:c,h:g};const M=p.ctx;M.globalCompositeOperation="copy",M.imageSmoothingEnabled=!1,M.drawImage(a,i.x,i.y,i.w,i.h,0,0,i.w,i.h),e.texSubImage2D(e.TEXTURE_2D,0,i.x,n-i.y-i.h,e.RGBA,e.UNSIGNED_BYTE,p.canvas)}else i=null,e.texSubImage2D(e.TEXTURE_2D,0,0,0,e.RGBA,e.UNSIGNED_BYTE,a);return r&&e.generateMipmap(e.TEXTURE_2D),i??null},B=v(),A=v();if(!B.ctx||!A.ctx)return null;const D=12,U=new Map;let ae=0;const re=(t,a)=>{const r=v();return r.canvas.width=t,r.canvas.height=a,r},E=(t,a,r,i)=>{const s=`${t}x${a}|${r}x${i}`;let n=U.get(s);if(!n){if(U.size>=D){let c="",g=1/0;for(const[u,k]of U)k.used<g&&([c,g]=[u,k.used]);const M=U.get(c);for(const u of M?[M.back,M.front]:[])u&&(u.canvas.width=u.canvas.height=0);U.delete(c)}U.set(s,n={back:re(t,a),front:null,used:0})}return r&&!n.front&&(n.front=re(r,i)),n.used=++ae,n},O={most:2},Se=(t,a)=>{const r=t.refraction;if(!r||t.blob?.material||W(r.blurMix??1)<1)return 0;const i=Math.max(0,r.blur??0)*Math.min(1,Math.max(.05,t.tune?.frostEdge??1))*a;return i>0?W(Math.floor(Math.log2(i*.8)-.5),0,O.most):0},T=new Map,j=v();if(!j.ctx)return null;const be=[],se=new Map,ce=.5,st=400,Ce=2e3;let $=!1,S=!1;const K={back:y(!0),front:y(!1)};e.activeTexture(e.TEXTURE3),e.bindTexture(e.TEXTURE_2D,K.front),e.activeTexture(e.TEXTURE0);const J=120;e.pixelStorei(e.UNPACK_FLIP_Y_WEBGL,!0),e.pixelStorei(e.UNPACK_PREMULTIPLY_ALPHA_WEBGL,!0),e.uniform1i(e.getUniformLocation(f,"uBack"),0),e.uniform1i(e.getUniformLocation(f,"uFront"),1),e.uniform1i(e.getUniformLocation(f,"uAround"),2);const Re={area:15e4,sigma:5,texel:2.5,most:3};e.uniform1i(e.getUniformLocation(f,"uFrostPic"),3);const q=e.getUniformLocation(f,"uFrostPass");let G=0;const ne={tex:null,fbo:null,w:0,h:0,broken:!1},Ot=(t,a)=>{if(ne.broken)return!1;if(ne.tex&&ne.w>=t&&ne.h>=a)return!0;const r=Math.max(ne.w,t),i=Math.max(ne.h,a);return ne.tex&&e.deleteTexture(ne.tex),ne.tex=e.createTexture(),e.activeTexture(e.TEXTURE3),e.bindTexture(e.TEXTURE_2D,ne.tex),C(!1),e.texStorage2D(e.TEXTURE_2D,1,e.RGBA8,r,i),ne.fbo??=e.createFramebuffer(),e.bindFramebuffer(e.FRAMEBUFFER,ne.fbo),e.framebufferTexture2D(e.FRAMEBUFFER,e.COLOR_ATTACHMENT0,e.TEXTURE_2D,ne.tex,0),ne.broken=e.checkFramebufferStatus(e.FRAMEBUFFER)!==e.FRAMEBUFFER_COMPLETE,e.bindFramebuffer(e.FRAMEBUFFER,null),ne.w=r,ne.h=i,!ne.broken},It=new Map,Lt=t=>(It.has(t)||It.set(t,e.getUniformLocation(f,t)),It.get(t)??null),Xe=[],$e=[],Ut=[],w=(t,a,r,i,s)=>{$e.push(t),Ut.push(r===void 0?1:i===void 0?2:s===void 0?3:4),Xe.push(a,r??0,i??0,s??0)},Yt=new Map,nt=()=>{for(let t=0;t<$e.length;t++){const a=t*4,r=Xe[a],i=Xe[a+1],s=Xe[a+2],n=Xe[a+3],c=Yt.get($e[t]);if(c&&c[0]===r&&c[1]===i&&c[2]===s&&c[3]===n)continue;c?[c[0],c[1],c[2],c[3]]=[r,i,s,n]:Yt.set($e[t],[r,i,s,n]);const g=Lt($e[t]);Ut[t]===1?e.uniform1f(g,r):Ut[t]===2?e.uniform2f(g,r,i):Ut[t]===3?e.uniform3f(g,r,i,s):e.uniform4f(g,r,i,s,n)}},vo=new WeakMap,_e=new Set,Wt=window.matchMedia("(prefers-reduced-motion: reduce)");let Qe=!1;const Xt=document.createElement("canvas");Xt.width=Xt.height=1;const x=Xt.getContext("2d",{willReadFrequently:!0}),jt=/^(?:#[0-9a-f]{3,8}|(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color)\([^()]*\)|black|white|transparent)$/i,Ge=new Map,Mt=t=>{if(!x)return[1,1,1,1];const a=jt.test(t)&&!/currentcolor/i.test(t),r=a?Ge.get(t):void 0;if(r)return[r[0],r[1],r[2],r[3]];const i=document.createElement("span");i.style.color=t,document.body.appendChild(i);const s=getComputedStyle(i).color;i.remove(),x.clearRect(0,0,1,1),x.fillStyle=s,x.fillRect(0,0,1,1);const[n,c,g,M]=x.getImageData(0,0,1,1).data;return a&&(Ge.size>400&&Ge.clear(),Ge.set(t,[n/255,c/255,g/255,M/255])),[n/255,c/255,g/255,M/255]};let St=!1;const ee={x:0,y:0,active:!1,moved:!1,mix:0},_={x:0,y:0,over:null,id:-1},He=new Map;let yo=!1;const Oe=t=>t.canvas.parentElement,oo=t=>!!t.blob&&Math.abs(_.x-(t.sx-t.bodyX+t.blob.x))<=t.blob.hx&&Math.abs(_.y-(t.sy+t.blob.y))<=t.blob.hy,ao=(t,a)=>{if((Math.abs(_.x-a.sx)>a.hx||Math.abs(_.y-a.sy)>a.hy)&&!oo(a))return!1;if(a.free)return!0;const r=Oe(t);return!!r&&_.over instanceof Node&&r.contains(_.over)&&!r.matches(':disabled, [data-disabled], [aria-disabled="true"]')},qt=t=>{const a=Oe(t);for(const[r,i]of He){const s=Oe(r);if(r!==t&&!i.free&&r.visible&&a&&s&&s!==a&&a.contains(s)&&ao(r,i))return!1}return!0},Vt=(t,a,r)=>{const i=He.get(t);if(!i)return!1;const s=i.press||i.key,n=s?Tt.press:0;if(r){const c=i.glow.x!==n;return i.glow.x=n,i.glow.v=0,c}return yt(i.glow,n,s?{omega:2*Math.PI/Math.max(Tt.rise,.01),zeta:W(1-Tt.riseBounce,.05,1)}:{omega:2*Math.PI/Math.max(Tt.fade,.01),zeta:1},a)},$t=":is([role=option],[role=menuitem],[data-glass-item],[data-glass-pick])",Ye=new Map,so=t=>{if(t<=0)return Fo;if(t>=1)return Ko;const a={...Fo};for(const r of Object.keys(a))a[r]=Je(Fo[r],Ko[r],t);return a},Ze=(t,a,r,i,s,n=!1)=>{const c=Oe(t);if(!c)return null;let g=Ye.get(t);g||Ye.set(t,g={glow:{x:0,v:0},spread:{x:0,v:0},x:0,y:0,hold:0,level:0,small:0,height:0,by:-1,key:!1,choice:!1,halo:!1});const M=c.getBoundingClientRect();g.glow.x<.08&&(g.spread.x=g.spread.v=0),g.x=a===void 0?0:W(a-(M.left+M.width/2),-M.width/2,M.width/2),g.y=r===void 0?0:W(r-(M.top+M.height/2),-M.height/2,M.height/2),g.choice=!!i,g.halo=n,g.height=(i??s??c).offsetHeight,g.small=i?0:1-Ct(2,2.4,(s??c).offsetWidth/Math.max(g.height,1));const u=so(g.small);return g.level=Math.min(Math.max(g.glow.x,0)+(i?u.select:1),u.stack),g.hold=u.hold,ue(),g},At=(t,a,r)=>{const i=Ye.get(t);if(!i)return!1;if(r){const u=i.glow.x!==0;return i.glow.x=i.glow.v=i.spread.x=i.spread.v=i.hold=0,u}const s=i.by!==-1||i.key||i.hold>0,n=i.hold>0;i.hold=Math.max(0,i.hold-a);const c=so(i.small),g=yt(i.glow,s?i.level:0,{omega:s?c.riseSpeed:c.fadeSpeed,zeta:1},a),M=yt(i.spread,s||i.glow.x>.004?1:0,{omega:c.spreadSpeed,zeta:1},a);return n||g||M&&i.glow.x>.004},Mo=t=>{const a=Ye.get(t);if(!a||a.glow.x<=.004)return;const r=so(a.small),i=Math.max(.5,t.grow??1),s=W(a.spread.x),n=a.choice?r.selectReach+r.selectSpread*s:r.reach+r.spread*s;return{x:a.x/i,y:a.y/i,r:a.height*n,amount:Math.max(0,a.glow.x)*r.amount,blob:1,halo:a.halo?{around:"body",amount:r.halo}:void 0}},ut=new Map,So=t=>{let a=ut.get(t);return a||ut.set(t,a={x:{x:0,v:0},y:{x:0,v:0},by:null,driftX:0,driftY:0,own:null,moved:"",scaled:""}),a},ko=(t,a)=>{const r=t.getBoundingClientRect();return{x:r.left+r.width/2-a.x.x,y:r.top+r.height/2-a.y.x}},no=(t,a)=>{a.by=null,t.held=!1},fe=(t,a,r)=>{const i=ut.get(t);if(!i&&t.grow===void 0)return!1;const s=Oe(t);if(!s)return!1;const n=i??So(t);n.by&&t.pull!==!0&&no(t,n);let c=1,g=1,M=!1;if(r)n.x.x=n.x.v=n.y.x=n.y.v=n.driftX=n.driftY=0;else if(n.by||n.x.x!==0||n.y.x!==0||n.x.v!==0||n.y.v!==0||n.driftX!==0||n.driftY!==0){const le=Math.max(s.offsetWidth,1),Q=Math.max(s.offsetHeight,1),oe=Math.max(le,Q),Z=oe<=we.smallUntil;let z=0,Pe=0;const I=n.by;if(I){const xe=ko(s,n),mt=Z?I.nowX-I.x-(xe.x-I.cx):I.nowX-W(I.nowX,xe.x-le/2,xe.x+le/2),he=Z?I.nowY-I.y-(xe.y-I.cy):I.nowY-W(I.nowY,xe.y-Q/2,xe.y+Q/2),ze=Z?we.smallReach+we.smallReachPerPx*oe:Math.min(we.reachMax,we.reach+we.reachPerPx*oe);z=da(mt,ze,we.resistance),Pe=da(he,ze,we.resistance),a>0&&(n.driftX+=((xe.x-I.lastX)/a-n.driftX)*Math.min(1,a*we.driftIn),n.driftY+=((xe.y-I.lastY)/a-n.driftY)*Math.min(1,a*we.driftIn)),I.lastX=xe.x,I.lastY=xe.y}else n.driftX=Math.abs(n.driftX)<1?0:n.driftX*Math.exp(-a*we.driftOut),n.driftY=Math.abs(n.driftY)<1?0:n.driftY*Math.exp(-a*we.driftOut);const Y=I?{omega:2*Math.PI/(we.follow+we.followPerPx*I.size),zeta:1}:{omega:2*Math.PI/we.release,zeta:1-we.releaseBounce},Ne=yt(n.x,z,Y,a),ge=yt(n.y,Pe,Y,a),Ue=Z?we.smallStretchMax:we.stretchMax,me=(xe,mt,he)=>Math.min(Ue,we.stretch*Math.abs(xe.x)/mt+we.stretchPerSpeed*Math.abs(xe.v)+we.stretchPerDrift*Math.abs(he)),Te=me(n.x,le,n.driftX),de=me(n.y,Q,n.driftY);c=(1+Te)/Math.sqrt(1+de),g=(1+de)/Math.sqrt(1+Te),M=!!I||Ne||ge||n.driftX!==0||n.driftY!==0}const u=Math.abs(n.x.x)>.01||Math.abs(n.y.x)>.01,k=`${n.x.x.toFixed(3)}px`,N=`${n.y.x.toFixed(3)}px`,L=u?n.own?`calc(${n.own[0]} + ${k}) calc(${n.own[1]??"0px"} + ${N})`:`${k} ${N}`:"",P=t.grow??1,F=Math.abs(c-1)<1e-4&&Math.abs(g-1)<1e-4,H=F?P===1?"":P.toFixed(4):`${(P*c).toFixed(5)} ${(P*g).toFixed(5)}`;(L!==n.moved||H!==n.scaled)&&(M=!0),L!==n.moved&&(s.style.translate=n.moved=L),H!==n.scaled&&(s.style.scale=n.scaled=H);const X=t.pulled??(t.pulled={x:0,y:0,sx:1,sy:1});return X.x=u?n.x.x:0,X.y=u?n.y.x:0,X.sx=F?1:c,X.sy=F?1:g,M},Eo=t=>{const a=ee.x-t.screenX,r=ee.y-t.screenY,i=Math.hypot(a,r),s=t.cursorLight?ee.mix:0;return{aim:s>0&&i>.5?Math.round(Math.atan2(r,a)*(360/Math.PI))*Math.PI/360:-Math.PI/2,mix:s}},et=(t,a)=>{const r=a.pointerLight!==!1?W(t.glow.x):0;if(r<=0)return null;const i=.2126*a.surface[0]+.7152*a.surface[1]+.0722*a.surface[2],s=t.onBlob&&t.blob?Math.max(t.blob.hx,t.blob.hy):Math.max(a.hx,a.hy),n=W(Tt.size*2*s,Tt.sizeMin,Math.max(Tt.sizeMin,Tt.sizeMax));return[t.x,t.y,n,r*W(Je(Tt.strengthDark,Tt.strength,Ct(.25,.6,i)))]},ro=4,To=Array.from({length:ro},(t,a)=>["uNear","uNearShape","uNearTint","uNearLine","uNearLook","uNearShade","uNearMirror","uNearGlow","uNearLight"].map(r=>`${r}[${a}]`)),io=Array.from({length:ro},(t,a)=>`uNearPair[${a}]`),Ft=To[0].length*4+2,lo=t=>t.refraction?t.strength*Math.max(0,t.tune?.mirror??1)*W((1-t.refraction.frost)/.4):0,rt=t=>{const a=t.reflection?W(t.reflection.height*te.reach,te.reachMin,Math.max(te.reachMin,te.reachMax)):0;return{deep:Math.max(.01,te.depth)*Math.max(1,Math.min(t.hx,t.hy,a||1/0)),reach:lo(t)>0&&t.reflection?a:0,soft:Math.max(0,te.soft)*a}},gt=new Map;let Kt=new Set,Jt=!1;const zo=(t,a)=>{const r=Oe(t);if(!r||!a||a.width<2||a.height<2)return null;const i=a.scale&&a.scale>0?a.scale:1,s=Math.max(0,Math.min(a.radius,a.hx-.5,a.hy-.5)),n=a.refraction?(a.band??0)*a.unit:0;return{v:t,m:a,host:r,g:i,sx:a.screenX,sy:a.screenY,x:a.screenX+a.bodyX*i,y:a.screenY,hx:Math.max(a.hx,.5*a.unit)*i,hy:Math.max(a.hy,.5*a.unit)*i,r:s*i,fr:Math.min(Math.max(s,n),Math.max(0,Math.min(a.hx,a.hy)-.5))*i,rest:Lo*a.unit*i,du:a.unit*i}},V=(t,a,r,i,s)=>{const n=1/t.du,c=a.m,g=c.refraction,M=c.border?Math.max(0,c.borderWidth??1):0,u=c.border??c.color;s.push((a.x-t.sx)*n,(a.y-t.sy)*n,a.hx*n,a.hy*n),s.push(a.r*n,a.fr*n,Math.max(r*n,.001),Math.max(c.bevel,2)*a.du*n),s.push(c.color[0],c.color[1],c.color[2],g?W(g.frost):0),s.push(u[0],u[1],u[2],M>0?W(c.borderAlpha??1):0),s.push((g?.refract??0)*a.du*n,g?1:0,M*a.g*n,Eo(c).aim),s.push(c.shadow*c.strength,c.shadowSoftness*a.du*n,c.shadowOffset*a.du*n,a.du*n);const k=rt(c),N=lo(t.m);s.push(k.deep*a.g*n,k.reach*a.g*n,k.soft*a.g*n,N>0?lo(c)/N:0);const L=c.glow??Mo(a.v);L?s.push((a.sx+L.x*a.g-t.sx)*n,(a.sy+L.y*a.g-t.sy)*n,L.r*a.g*n,Math.max(0,L.amount)):s.push(0,0,1,0);const P=He.get(a.v),F=P?et(P,c):null;F?s.push((a.sx+F[0]*a.g-t.sx)*n,(a.sy+F[1]*a.g-t.sy)*n,F[2]*a.g*n,F[3]):s.push(0,0,1,0),s.push(t.host.compareDocumentPosition(a.host)&Node.DOCUMENT_POSITION_FOLLOWING?1:0,i)},it=t=>{const a=[],r=new Set;for(const c of _e){if(c.button!==!0||!c.visible)continue;r.add(c);let g=t.get(c);g===void 0&&t.set(c,g=c.lens(!1));const M=zo(c,g);M&&a.push(M)}Kt=r;const i=new Set,s=new Set,n=new Set;for(const c of a){const g=[];for(const L of a){if(L===c||c.host.contains(L.host)||L.host.contains(c.host))continue;const P=ya(Math.min(c.rest,L.rest));if(P<=0)continue;const F=Math.max(Math.abs(L.x-c.x)-c.hx-L.hx,Math.abs(L.y-c.y)-c.hy-L.hy),H=P*(1-Ct(.5,1,F/P));H>.05&&g.push({b:L,gap:F,k:H,join:(1-Ct(P/4,P/2,F))*W(Ht.light)})}g.sort((L,P)=>L.gap-P.gap);const M=[],u=[];for(const{b:L,k:P,join:F}of g.slice(0,ro))V(c,L,P,F,M),u.push(L.host);const k=gt.get(c.v);((k?.length??0)!==M.length||M.some((L,P)=>L!==k[P]))&&i.add(c.v),M.length?(gt.set(c.v,M),n.add(c.v)):gt.delete(c.v);const N=c.v.near??[];(N.length!==u.length||u.some(L=>!N.includes(L)))&&(c.v.near=u.length?u:void 0,s.add(c.v))}for(const c of[...gt.keys()])n.has(c)||(gt.delete(c),i.add(c));return{changed:i,regrouped:s}},ke={grain:32,most:.85},Le=(t,a,r,i,s,n)=>{const c=a.refraction;if(!c?.part||n||(c.blur??0)>0||(c.radial??0)>0||c.bezel&&c.bezel.depth>0||c.magnify<=-1||a.blob||a.droplet&&a.droplet.r>0||a.droplets?.length||t.button===!0&&Ht.on&&gt.get(t)?.length)return null;const g=a.unit,M=c.magnify>=0?1:1/(1+c.magnify),u=Math.max(a.hx,g/2)+2,k=Math.max(a.hy,g/2)+2,N=Math.abs(c.refract)*(1+.35*Math.abs(c.dispersion))*g,L=Math.max(c.blurCenter,c.blurEdge)+Math.log2(Math.max(g*r/2.27,.001)),P=2**(Math.ceil(Math.max(L,0))+2)+4,F=(oe,Z,z)=>{const Pe=Math.max(0,Math.floor(W(oe*r,0,z)-P)),I=Math.min(z,Math.ceil(W(Z*r,0,z)+P)),Y=Math.min(z,Math.ceil((I-Pe)/ke.grain)*ke.grain);return[Math.max(0,Math.min(Pe,z-Y)),Y]},[H,X]=F(a.cx+Math.min(0,M*(a.bodyX-u))-N,a.cx+Math.max(0,M*(a.bodyX+u))+N,i),[le,Q]=F(a.cy-M*k-N,a.cy+M*k+N,s);return X*Q<ke.most*i*s?{x:H,y:le,w:X,h:Q}:null},tt=(t,a)=>!t||!!a&&t.x<=a.x&&t.y<=a.y&&t.x+t.w>=a.x+a.w&&t.y+t.h>=a.y+a.h,Ae={pad:3,most:.85},wt=(t,a,r,i,s,n)=>{if(s||n||t.blob||t.droplet&&t.droplet.r>0||t.droplets?.length)return null;const c=t.unit,g=Math.max(t.hx/c,.5),M=Math.max(t.hy/c,.5);let u=g,k=M,N=M;if(t.shadow*t.strength>0){const oe=t.shadowSoftness,Z=t.shadowOffset;if(!(oe>0)||!Number.isFinite(Z))return null;u=g+1.5*oe,k=M+Math.max(0,oe-Z,1.5*oe-1.6*Z),N=M+Math.max(0,oe+Z,1.5*oe+1.6*Z)}const L=c*a,P=(t.cx+t.bodyX)/c,F=t.cy/c,H=Math.max(0,Math.floor((P-u)*L)-Ae.pad),X=Math.min(r,Math.ceil((P+u)*L)+Ae.pad),le=Math.max(0,Math.floor((F-k)*L)-Ae.pad),Q=Math.min(i,Math.ceil((F+N)*L)+Ae.pad);return X>H&&Q>le&&(X-H)*(Q-le)<Ae.most*r*i?{x:H,y:le,w:X-H,h:Q-le}:null},Nt=(t,a,r,i)=>{const s=i!==void 0?i:t.lens(a);let n=vo.get(t);if(n||vo.set(t,n={sent:[],box:""}),!s||s.width<2||s.height<2){t.ctx.clearRect(0,0,t.canvas.width,t.canvas.height),n.sent.length=0;return}const c=`${s.left}|${s.top}|${s.width}|${s.height}`;if(c!==n.box){n.box=c;const R=t.canvas.style;R.left=`${s.left}px`,R.top=`${s.top}px`,R.width=`${s.width}px`,R.height=`${s.height}px`}const g=Math.min(window.devicePixelRatio||1,2),M=Math.max(2,Math.round(s.width*g)),u=Math.max(2,Math.round(s.height*g));(t.canvas.width!==M||t.canvas.height!==u)&&(t.canvas.width=M,t.canvas.height=u,n.sent.length=0);const k=s.unit,N=s.refraction;let L=!0,P,F;const H=!!N&&N.paint.length>1,X=Se(s,g),le=N?.part?Le(t,s,g,M,u,X):null;if(N){P=T.get(t),P||T.set(t,P={back:{tex:null,w:0,h:0},front:{tex:null,w:0,h:0},w:0,h:0,skip:0,at:0,held:null});const R=performance.now(),qe=P.w===M&&P.h===u&&P.skip===X,Ve=tt(P.held,le);if(L=!r&&qe&&Ve&&R-P.at<J,!L){const ht=X?Math.max(2,Math.ceil(M/2**X)):M,zt=X?Math.max(2,Math.ceil(u/2**X)):u,Ke=E(ht,zt,H?M:0,H?u:0);Ke.back.ctx.setTransform(1,0,0,1,0,0),Ke.back.ctx.clearRect(0,0,ht,zt),X?Ke.back.ctx.setTransform(ht/s.width,0,0,zt/s.height,0,0):Ke.back.ctx.setTransform(g,0,0,g,0,0),H&&Ke.front&&(Ke.front.ctx.setTransform(1,0,0,1,0,0),Ke.front.ctx.clearRect(0,0,M,u),Ke.front.ctx.setTransform(g,0,0,g,0,0)),L=N.paint(Ke.back.ctx,(Ke.front??A).ctx)===!1&&qe&&Ve,L||(F=Ke,P.w=M,P.h=u,P.skip=X,P.at=R)}}Xe.length=$e.length=Ut.length=0;const Q=N?W((1-N.frost)/.4):0,oe=s.strength*Math.max(0,s.tune?.mirror??1)*Q,Z=oe>.001?s.reflection:void 0;if(a&&s.reflection&&!Z){const R=se.get(t);R&&(R.due=!0)}let z;if(Z){let R=se.get(t);R||se.set(t,R={pic:{tex:null,w:0,h:0},w:0,h:0,at:0,left:0,top:0,reach:0,due:!0,timer:0,busy:!1});const qe=R,Ve=W(Z.height*te.reach,te.reachMin,Math.max(te.reachMin,te.reachMax)),ht=Math.max(2,Math.ceil((s.width+2*Ve)*ce)),zt=Math.max(2,Math.ceil((s.height+2*Ve)*ce)),Ke=performance.now();if((a||Z.live&&r||R.w!==ht||R.h!==zt||R.reach!==Ve)&&(R.due=!0),R.due&&R.w&&$&&!Z.live&&Ke-R.at<Ce)R.busy=!0;else if(R.due&&R.w&&Ke-R.at<st)R.timer||(R.timer=window.setTimeout(()=>{qe.timer=0,se.get(t)===qe&&(t.repaint=!0,ue())},st-(Ke-R.at)));else if(R.due){R.due=!1,(j.canvas.width!==ht||j.canvas.height!==zt)&&(j.canvas.width=ht,j.canvas.height=zt);const Io=j.ctx;Io.setTransform(1,0,0,1,0,0),Io.clearRect(0,0,ht,zt),Io.setTransform(ce,0,0,ce,Ve*ce,Ve*ce),Z.paint(Io,Ve),z=R,R.w=ht,R.h=zt,R.at=Ke,R.left=s.left,R.top=s.top,R.reach=Ve,be.push(R),L=!1}w("uAroundBox",(R.left-s.left-R.reach)/k,(R.top-s.top-R.reach)/k,R.w/ce/k,R.h/ce/k),w("uAroundScale",ce*k),w("uReach",Ve/k)}else w("uAroundBox",0,0,1,1),w("uAroundScale",1),w("uReach",0);w("uTextured",N?1:0),w("uRefract",N?.refract??0),w("uMag",N?.magnify??0),w("uDisp",N?.dispersion??0),w("uBlurCenter",N?.blurCenter??0),w("uBlurEdge",N?.blurEdge??0),w("uBlurShift",Math.log2(Math.max(k*g/2.27,.001))),w("uFrost",N?.frost??0),w("uBackSkip",X),w("uFrostBlur",Math.max(0,N?.blur??0)/k),w("uFrostMix",W(N?.blurMix??1));const Pe=Math.max(0,N?.radial??0);w("uRadial",Pe*window.innerWidth/k,Pe*window.innerHeight/k);const I=N?.bezel&&N.bezel.depth>0?N.bezel:void 0;w("uBezel",I?I.depth/k:0,I?I.bend/k:0,I?W(I.zoom??1,.25,8):1,I?Math.max(0,I.split??0):0),w("uBezelShine",I?W(I.shine??0):0),w("uCssPx",1/k),w("uSize",M,u),w("uUnit",k*g),w("uDevicePx",1/(k*g)),w("uCenter",s.cx/k,s.cy/k),w("uHalf",Math.max(s.hx/k,.5),Math.max(s.hy/k,.5));const Y=Math.max(0,Math.min(s.radius,s.hx-.5,s.hy-.5)/k);w("uRadius",Y);const Ne=N?I?I.depth/k:s.band??0:0;w("uBand",Ne);const ge=R=>Math.min(Math.max(R,Ne),Math.max(0,(Math.min(s.hx,s.hy)-.5)/k));w("uFieldRadius",ge(Y));const[Ue,me,Te,de]=s.corners?s.corners.map(R=>Math.max(0,Math.min(R,s.hx-.5,s.hy-.5)/k)):[Y,Y,Y,Y];w("uCorners",Ue,me,Te,de),w("uFieldCorners",ge(Ue),ge(me),ge(Te),ge(de)),w("uBodyX",s.bodyX/k),w("uDrop",(s.droplet?.x??0)/k,(s.droplet?.r??0)/k,(s.droplet?.k??0)/k);const xe=s.droplets,mt=xe?Math.min(fa.length,xe.length):0;w("uDropCount",mt);for(let R=0;R<mt;R++)w(fa[R],xe[R].x/k,xe[R].y/k,xe[R].r/k,xe[R].k/k);const he=s.blob;w("uBlob",(he?.x??0)/k,(he?.y??0)/k,(he?.hx??0)/k,(he?.hy??0)/k),w("uBlobShape",(he?.r??0)/k,(he?.k??0)/k),w("uBlobNeck",(he?.neck?.x??0)/k,(he?.neck?.w??0)/k),w("uBlobFade",he?.fade?.amount??0,he?.fade?.reach??.5);const ze=he?.material;w("uBlobMat",W(ze?.frost??0),Math.max(0,ze?.blur??0)/k,Math.max(.05,ze?.bendCurve??1.6),.35*Math.max(.05,ze?.bendDepth??1)),w("uBlobLine",Math.max(0,ze?.borderWidth??0)/k,W(ze?.borderAlpha??0),ze?1:0,W(ze?.borderShade??1));const po=ze?.color??s.color;w("uBlobLook",po[0],po[1],po[2],Math.max(0,ze?.saturation??s.tune?.saturation??1)),w("uBevel",Math.max(s.bevel,2));const We=s.tune??{};w("uRim",.55*s.strength*(We.rim??1)),w("uCaustic",.08*s.strength*(We.caustic??1)),w("uInner",.1*s.strength*(We.inner??1)),w("uTopRefl",.3*s.strength*(We.reflection??1)),w("uTopBase",.02*s.strength*(We.reflection??1)),w("uRimWidth",Math.max(.05,We.rimWidth??1)),w("uFresnel",.02*(We.fresnel??1));const eo=s.reflection?W(s.reflection.height*te.reach,te.reachMin,Math.max(te.reachMin,te.reachMax)):0,Oo=Math.max(.01,te.depth)*Math.max(1,Math.min(s.hx,s.hy,eo||1/0))/k;w("uMirror",W(te.line)*oe,te.band*oe,Oo,W(te.dim)),w("uSoft",Math.max(0,te.soft)*eo/k);const go=Math.max(te.near+te.mid+te.far,.001);w("uSeen",te.near/go,te.mid/go,te.far/go,Math.max(0,te.gain)),w("uBounce",Math.max(0,te.bounce),W(te.tint)*Q),w("uFall",Math.max(.05,te.fall)),w("uUnder",Math.max(0,te.under),Math.max(te.under+.001,te.underFull)),w("uBendCurve",Math.max(.05,We.bendCurve??1.6)),w("uEdgeBand",.35*Math.max(.05,We.bendDepth??1)),w("uSaturation",Math.max(0,We.saturation??1)),w("uFrostEdge",Math.max(.05,We.frostEdge??1)),w("uShadow",s.shadow*s.strength),w("uShadowSoft",s.shadowSoftness),w("uShadowOffset",s.shadowOffset),w("uShadowFlush",s.shadowFlush?1:0),w("uSurface",...s.surface),w("uColor",...s.color),w("uEdgeClear",s.edgeClear),w("uBorder",...s.border??s.color);const mo=s.outline&&s.outline.alpha>0?Math.max(0,s.outline.width):0;w("uBorderWidth",s.border?(Math.max(0,s.borderWidth??1)+mo)/k:0),w("uOutline",...s.outline?.color??s.color,mo?W(s.outline.alpha):0),w("uOutlineWidth",mo/k),w("uBorderAlpha",W(s.borderAlpha??1));const{aim:Bo,mix:De}=Eo(s);w("uLightDir",Math.cos(Bo),Math.sin(Bo)),w("uLightMix",De);const ye=s.glow??Mo(t);w("uGlow",(ye?.x??0)/k,(ye?.y??0)/k,(ye?.r??0)/k,Math.max(0,ye?.amount??0)),w("uGlowHalo",ye?.halo?ye.halo.around==="blob"&&he?2:1:0,W(ye?.halo?.amount??0)),w("uGlowBlob",W(ye?.blob??1));let ie=He.get(t);const xt=s.lightOf&&s.lightOf!==t?He.get(s.lightOf):void 0;if(xt)ie={...xt,x:xt.x+xt.sx-xt.bodyX-s.screenX,y:xt.y+xt.sy-s.screenY};else if(s.pointerLight!==!1){if(!ie){const qe=Oe(t);ie={glow:{x:0,v:0},x:0,y:0,press:!1,key:!1,free:!!qe&&getComputedStyle(qe).pointerEvents==="none",sx:0,sy:0,hx:0,hy:0,bodyX:0,blob:null,onBlob:!1},He.set(t,ie)}ie.sx=s.screenX+s.bodyX,ie.sy=s.screenY,ie.hx=s.hx,ie.hy=s.hy,ie.bodyX=s.bodyX,ie.blob=he?{x:he.x,y:he.y,hx:he.hx,hy:he.hy}:null;const R=ie.press||_.id!==-1&&ao(t,ie)&&qt(t);R!==ie.press&&(yo=!0,R&&(ie.x=_.x-s.screenX,ie.y=_.y-s.screenY,ie.onBlob=oo(ie)&&(Math.abs(_.x-ie.sx)>ie.hx||Math.abs(_.y-ie.sy)>ie.hy))),ie.press=R}const to=ie?et(ie,s):null;to?w("uLight",to[0]/k,to[1]/k,to[2]/k,to[3]):w("uLight",0,0,1,0);const pt=t.button===!0&&Ht.on?gt.get(t):void 0,kt=pt?Math.min(ro,pt.length/Ft):0;w("uNearCount",kt),kt&&w("uNearFade",Math.max(.01,Ht.lightFade));for(let R=0;R<kt;R++){const qe=To[R];for(let Ve=0;Ve<qe.length;Ve++){const ht=R*Ft+Ve*4;w(qe[Ve],pt[ht],pt[ht+1],pt[ht+2],pt[ht+3])}w(io[R],pt[R*Ft+Ft-2],pt[R*Ft+Ft-1])}if(L&&n.sent.length===Xe.length&&Xe.every((R,qe)=>R===n.sent[qe]))return;n.sent=Xe.slice(),(o.width<M||o.height<u)&&(o.width=Math.max(o.width,M),o.height=Math.max(o.height,u)),e.viewport(0,0,M,u),e.activeTexture(e.TEXTURE0),P&&F?P.held=m(P.back,F.back.canvas,!0,le):e.bindTexture(e.TEXTURE_2D,P?.back.tex??K.back),e.activeTexture(e.TEXTURE1),P&&F?.front&&H?m(P.front,F.front.canvas,!1):e.bindTexture(e.TEXTURE_2D,H&&P?.front.tex||K.front),e.activeTexture(e.TEXTURE2),z?m(z.pic,j.canvas,!0):e.bindTexture(e.TEXTURE_2D,Z&&se.get(t)?.pic.tex||K.back),nt();const Et=N&&!he?.material?Math.max(0,N.blur??0)*Math.min(1,Math.max(.05,We.frostEdge??1))*g:0,Be=Et>=Re.sigma&&4*s.hx*s.hy*g*g>=Re.area?Math.min(Re.most,Math.floor(Et/Re.texel)):0,ta=Be>=2?Math.ceil(M/Be)+1:0,oa=Be>=2?Math.ceil(u/Be)+1:0;if(Be>=2&&Ot(ta,oa)){const R=1/(Be*ne.w),qe=1/(Be*ne.h);e.activeTexture(e.TEXTURE3),e.bindTexture(e.TEXTURE_2D,K.front),e.bindFramebuffer(e.FRAMEBUFFER,ne.fbo),e.invalidateFramebuffer(e.FRAMEBUFFER,[e.COLOR_ATTACHMENT0]),e.viewport(0,0,ta,oa),e.uniform4f(q,1,Be,R,qe),e.drawArrays(e.TRIANGLES,0,3),e.bindFramebuffer(e.FRAMEBUFFER,null),e.viewport(0,0,M,u),e.bindTexture(e.TEXTURE_2D,ne.tex),e.uniform4f(q,2,Be,R,qe),G=2}else G&&(e.uniform4f(q,0,1,0,0),G=0);const at=wt(s,g,M,u,kt,!!ye?.halo);at&&(e.enable(e.SCISSOR_TEST),e.scissor(at.x,u-at.y-at.h,at.w,at.h)),e.drawArrays(e.TRIANGLES,0,3),t.ctx.clearRect(0,0,M,u),at?(e.disable(e.SCISSOR_TEST),t.ctx.drawImage(o,at.x,o.height-u+at.y,at.w,at.h,at.x,at.y,at.w,at.h)):t.ctx.drawImage(o,0,o.height-u,M,u,0,0,M,u),t.drawn?.()},dt=new Set,ft=t=>{let a=!1;for(const r of[...dt])r(t)?a=!0:dt.delete(r);return a};let Pt=!1,ot=0;const Qt=t=>{const a=ot?Math.min((t-ot)/1e3,.03333333333333333):.016666666666666666;ot=t,Pt=ft(a),Pt?requestAnimationFrame(Qt):ot=0},lt=()=>{Pt||!dt.size||(Pt=!0,requestAnimationFrame(Qt))};let Fe=0,bt=0;const ct=()=>document.documentElement.hasAttribute("data-youyu-resizing"),Ie=t=>{if(Fe=0,Qe||ct()){bt=0;return}const a=bt?Math.min((t-bt)/1e3,1/30):1/60;bt=t;const r=Wt.matches,i=ee.active&&!r?1:0,s=ee.mix;ee.mix+=(i-ee.mix)*Math.min(1,a*6),Math.abs(ee.mix-i)<.002&&(ee.mix=i);const n=ee.moved||ee.mix!==s;ee.moved=!1;let c=ee.mix!==i;$=S||c,ft(a)&&(c=$=!0);const g=[];let M=Jt;Jt=!1,St=!1;for(const u of _e){const k=u.step(a,r),N=fe(u,a,r),L=k||N,P=Vt(u,a,r),F=At(u,a,r),H=P||F;(L||H)&&(c=$=!0);const X=u.button===!0;if(X&&u.visible!==Kt.has(u)&&(M=!0),!u.visible)continue;!r&&u.cursorLight!==!1&&(St=!0);const le=u.repaint===!0;if(L||H||u.dirty||le||n){const Q=u.dirty;u.dirty=!1,u.repaint=!1,X?g.push({v:u,refresh:Q,repaint:L||Q||le}):Nt(u,Q,L||Q||le)}}if(St||(ee.active=!1,ee.mix=0),g.length||M){const u=new Map;for(const L of g)u.set(L.v,L.v.lens(L.refresh));const{changed:k,regrouped:N}=it(u);for(const L of g)Nt(L.v,L.refresh,L.repaint||N.has(L.v),u.get(L.v));for(const L of k)L.visible&&!g.some(P=>P.v===L)&&Nt(L,!1,N.has(L),u.get(L))}if(yo&&(c=!0),yo=!1,c)for(const u of be)u.busy=!0;if(be.length=0,S=c,c)ue();else{Fe||(bt=0);let u=!1;for(const[k,N]of se)N.busy&&(N.busy=!1,N.due=!0,N.at=0,k.repaint=!0,u=!0);u&&ue()}},ue=()=>{!Fe&&!Qe&&!ct()&&(Fe=requestAnimationFrame(Ie))},Zt=()=>{for(const t of _e)t.dirty=!0;ue()},Do=new AbortController,{signal:pe}=Do;window.addEventListener("pointermove",t=>{!St||t.pointerType!=="mouse"||(ee.x=t.clientX,ee.y=t.clientY,ee.active=!0,ee.moved=!0,ue())},{passive:!0,signal:pe}),document.documentElement.addEventListener("pointerleave",()=>{ee.active&&(ee.active=!1,ee.moved=!0,ue())},{signal:pe}),window.addEventListener("pointerdown",t=>{if(t.button!==0||Wt.matches||!(t.target instanceof Node)||Ho.has(t))return;let a=null,r=null;for(const n of _e){const c=Oe(n);if(!(n.pull!==!0||!c||!c.contains(t.target)||c.matches(':disabled, [data-disabled], [aria-disabled="true"]'))){if(ut.get(n)?.by)return;(!r||r.contains(c))&&(a=n,r=c)}}if(!a||!r)return;const i=So(a);if(!i.moved){const n=getComputedStyle(r).translate;i.own=!n||n==="none"?null:n.split(" ")}const s=ko(r,i);i.by={id:t.pointerId,x:t.clientX,y:t.clientY,nowX:t.clientX,nowY:t.clientY,cx:s.x,cy:s.y,lastX:s.x,lastY:s.y,size:Math.max(r.offsetWidth,r.offsetHeight)},i.driftX=i.driftY=0,a.held=!0,ue()},{passive:!0,capture:!0,signal:pe}),window.addEventListener("pointermove",t=>{for(const a of ut.values())a.by?.id===t.pointerId&&(a.by.nowX=t.clientX,a.by.nowY=t.clientY,ue())},{passive:!0,capture:!0,signal:pe});const co=t=>{for(const[a,r]of ut)r.by?.id===t.pointerId&&(no(a,r),ue())};window.addEventListener("pointerup",co,{passive:!0,capture:!0,signal:pe}),window.addEventListener("pointercancel",co,{passive:!0,capture:!0,signal:pe});const _t=()=>{ee.moved=!0,ue()};window.addEventListener("pointermove",t=>{t.pointerId===_.id&&(_.x=t.clientX,_.y=t.clientY,_.over=t.target,_t())},{passive:!0,capture:!0,signal:pe}),window.addEventListener("pointerdown",t=>{t.button!==0||Ho.has(t)||(_.x=t.clientX,_.y=t.clientY,_.over=t.target,_.id=t.pointerId,_t())},{passive:!0,capture:!0,signal:pe});const ho=t=>{if(t.pointerId===_.id){_.id=-1;for(const a of He.values())a.press=!1;_t()}};window.addEventListener("pointerup",ho,{passive:!0,capture:!0,signal:pe}),window.addEventListener("pointercancel",ho,{passive:!0,capture:!0,signal:pe}),window.addEventListener("pointerdown",t=>{if(t.button!==0||Ho.has(t)||!(t.target instanceof Node))return;const a=t.target instanceof Element?t.target.closest($t):null,r=a&&!a.matches('[data-disabled], [aria-disabled="true"]')?a:null;let i=null,s=null;for(const c of _e){const g=Oe(c);!g||g.matches(':disabled, [data-disabled], [aria-disabled="true"]')||(c.button===!0?!(c.pressArea??g).contains(t.target):!r||c.choices===!1||!c.visible||!g.contains(r))||(!s||s.contains(g))&&(i=c,s=g)}const n=i&&Ze(i,t.clientX,t.clientY,i.button===!0?void 0:r??void 0);n&&(n.by=t.pointerId)},{passive:!0,capture:!0,signal:pe});const Ee=t=>{for(const a of Ye.values())a.by===t.pointerId&&(a.by=-1,ue())};window.addEventListener("pointerup",Ee,{passive:!0,capture:!0,signal:pe}),window.addEventListener("pointercancel",Ee,{passive:!0,capture:!0,signal:pe});const uo=t=>{if(t.key!==" "&&t.key!=="Enter")return;const a=t.type==="keydown";if(a&&t.repeat)return;if(!a){for(const g of Ye.values())g.key=!1;return ue()}const r=document.activeElement;if(!r)return;const i=r.closest($t),s=i&&!i.matches('[data-disabled], [aria-disabled="true"]')?i:null;let n=null,c=null;for(const g of _e){const M=Oe(g);if(!(!M||M.matches(':disabled, [data-disabled], [aria-disabled="true"]')))if(g.button===!0){if(!r.contains(g.canvas))continue;const u=Ze(g);u&&(u.key=!0)}else s&&g.choices!==!1&&g.visible&&M.contains(s)&&(!c||c.contains(M))&&(n=g,c=M)}if(n&&s){const g=s.getBoundingClientRect(),M=Ze(n,g.left+g.width/2,g.top+g.height/2,s);M&&(M.key=!0)}ue()};window.addEventListener("keydown",uo,{capture:!0,signal:pe}),window.addEventListener("keyup",uo,{capture:!0,signal:pe}),window.addEventListener("focusout",()=>{for(const t of Ye.values())t.key=!1;ue()},{capture:!0,signal:pe});const vt=t=>{if(t.key!==" "&&t.key!=="Enter")return;const a=t.type==="keydown";if(a&&t.repeat)return;const r=document.activeElement;for(const[i,s]of He){const n=a&&!s.free&&!!r&&r.contains(i.canvas);n&&!s.key&&!s.press&&(s.x=s.bodyX,s.y=0),s.key=n}ue()};window.addEventListener("keydown",vt,{capture:!0,signal:pe}),window.addEventListener("keyup",vt,{capture:!0,signal:pe}),window.addEventListener("focusout",()=>{for(const t of He.values())t.key=!1;ue()},{capture:!0,signal:pe});const je=new MutationObserver(Zt);je.observe(document.documentElement,{attributes:!0,attributeFilter:["class","data-theme","style","data-youyu-resizing"]});const fo=window.matchMedia("(prefers-color-scheme: dark)");fo.addEventListener("change",Zt),window.addEventListener("resize",Zt,{passive:!0,signal:pe});const Ro={add:t=>{if(Qe){t.lost();return}_e.add(t),Jt=!0,ue()},remove:t=>{_e.delete(t),St&&t.cursorLight!==!1&&ue(),He.delete(t),Ye.delete(t),t.button===!0&&(Jt=!0,ue()),gt.delete(t),Kt.delete(t),t.near=void 0;const a=ut.get(t);if(a){ut.delete(t),t.held=!1;const s=Oe(t);s&&a.moved&&(s.style.translate=""),s&&a.scaled&&(s.style.scale="")}const r=se.get(t);r&&(se.delete(t),clearTimeout(r.timer),Qe||e.deleteTexture(r.pic.tex));const i=T.get(t);i&&(T.delete(t),Qe||(e.deleteTexture(i.back.tex),e.deleteTexture(i.front.tex)))},wake:ue,light:(t,a)=>{t.button===!0||a?.press?Ze(t,void 0,void 0,void 0,a?.on,a?.press===!0&&t.button!==!0):Ze(t,void 0,void 0,a?.on??Oe(t)??void 0)},lit:t=>(Ye.get(t)?.glow.x??0)>.004||(He.get(t)?.glow.x??0)>.004,drive:t=>(dt.add(t),Qe?lt():ue(),()=>{dt.delete(t)}),resolveColor:Mt};return o.addEventListener("webglcontextlost",()=>{if(!Qe){Qe=!0,Fe&&(cancelAnimationFrame(Fe),Fe=0),Do.abort(),je.disconnect(),fo.removeEventListener("change",Zt);for(const t of se.values())t.timer&&clearTimeout(t.timer);se.clear(),T.clear(),be.length=0;for(const t of U.values())t.back.canvas.width=t.back.canvas.height=0,t.front&&(t.front.canvas.width=t.front.canvas.height=0);U.clear(),B.canvas.width=B.canvas.height=0,A.canvas.width=A.canvas.height=0,j.canvas.width=j.canvas.height=0,p.canvas.width=p.canvas.height=0,o.width=o.height=0,It.clear(),Yt.clear(),Ge.clear(),He.clear(),Ye.clear(),gt.clear(),Kt.clear();for(const t of _e)t.near=void 0,t.lost(),t.ctx.clearRect(0,0,t.canvas.width,t.canvas.height);_e.clear();for(const[t,a]of ut){const r=Oe(t);t.held=!1,r&&a.moved&&(r.style.translate=""),r&&a.scaled&&(r.style.scale="")}ut.clear(),lt(),No===Ro&&(No=void 0)}},{once:!0}),Ro}let No;function Ma(){return typeof window>"u"?null:(No===void 0&&(No=Ha()),No)}const pa=1.08,Ya=1.04,ga=.08,ja=6,qa=.25,Jo=new WeakMap,es=o=>Jo.get(o)?.(),ma=.16,xa=.15,Xo={x:24,y:20},Co={amount:.5,in:30,out:5,even:4,back:12},$o={after:120,apart:50};let wa=0,Sa=0;function Va(o,e){const l=()=>{const d=Math.max(wa,Sa+$o.after)-performance.now();if(d>0)return o(window.setTimeout(l,d));wa=performance.now()+$o.apart,o(0),e()};o(window.setTimeout(l,$o.after))}const Yo=24,jo=128,Ka=`
${Ua}
/* Layered, so a utility class on the host (absolute, fixed) still wins over relative. */
@layer components{:where([data-glass-host]){position:relative;isolation:isolate}}
/* Unlayered on purpose: once the glass draws, it must beat the host's own fill utilities. */
/* No grey flash on a tap: the glass answers the press itself. */
[data-glass-host],[data-glass-anchor]{-webkit-tap-highlight-color:transparent}
[data-glass-host][data-glass-ready]{background:transparent!important;border-color:transparent!important;box-shadow:none!important;-webkit-backdrop-filter:none!important;backdrop-filter:none!important}
@keyframes glass-marquee{to{transform:translateX(-50%)}}
[data-glass-marquee]{animation:glass-marquee var(--glass-marquee-duration,5s) linear infinite}
/* Swapped labels and icons rise from a soft blur; a check draws itself in. */
@keyframes glass-in{from{opacity:0;filter:blur(3px);transform:translateY(4px)}}
[data-glass-in]{animation:glass-in var(--glass-swap-time,.38s) var(--glass-swap-ease,cubic-bezier(.2,.8,.2,1)) both}
/* What a button says changes letter by letter, each letter out of a blur and the dark (GlassSwap). */
@keyframes glass-letter{from{opacity:0;filter:blur(10px) brightness(0)}}
[data-glass-letter]{animation:glass-letter var(--glass-letter-time,.4s) var(--glass-letter-ease,ease-out) both;animation-delay:calc(var(--glass-c,0) * .01s)}
@keyframes glass-draw{from{stroke-dashoffset:25}}
[data-glass-draw]{stroke-dasharray:25;animation:glass-draw .42s cubic-bezier(.65,0,.35,1) .12s both}
@keyframes glass-spin{to{transform:rotate(1turn)}}
[data-glass-spin]{animation:glass-spin .8s linear infinite}
[data-glass-ready] [data-glass-fallback]{visibility:hidden}
/* A hidden fallback stops moving too. Its marquee ran on unseen, on the main thread, and made the browser work out the page's layers again on every frame of anything else on the page. */
[data-glass-ready] [data-glass-fallback] [data-glass-marquee]{animation:none}
/* Reduced motion keeps what is not movement: a swap fades, a spinner breathes instead of turning. */
@keyframes glass-fade{from{opacity:0}}
@keyframes glass-breathe{50%{opacity:.35}}
@media (prefers-reduced-motion:reduce){[data-glass-marquee],[data-glass-draw]{animation:none}[data-glass-in],[data-glass-letter]{animation:glass-fade .15s ease-out both}[data-glass-spin]{animation:glass-breathe 1.6s ease-in-out infinite}}
`;function Qo(o,e){if(Object.is(o,e))return!0;if(Array.isArray(o)&&Array.isArray(e))return o.length===e.length&&o.every((h,f)=>Qo(h,e[f]));if(!Me.isValidElement(o)||!Me.isValidElement(e)||o.type!==e.type||o.key!==e.key)return!1;const l=o.props,d=e.props;for(const h of new Set([...Object.keys(l),...Object.keys(d)])){const f=l[h],b=d[h];if(h==="children"){if(!Qo(f,b))return!1}else if((h==="icon"||(f===null||typeof f!="object")&&typeof f!="function"||(b===null||typeof b!="object")&&typeof b!="function")&&!Object.is(f,b)&&!(typeof f=="function"&&typeof b=="function"))return!1}return!0}function ts(o){return Me.useSyncExternalStore(Oa,()=>Ia(o),()=>o??"default")}function Ja({children:o}){const[e,l]=Me.useState({look:o,turn:0}),d=Array.isArray(o);if(!d&&!Qo(e.look,o)&&l({look:o,turn:e.turn+1}),d)return ve.jsx(ve.Fragment,{children:o.map((h,f)=>ve.jsx(Ja,{children:h},f))});if(e.turn===0||o===null||o===void 0||typeof o=="boolean")return ve.jsx(ve.Fragment,{children:o});if(typeof o=="string"||typeof o=="number"){const h=String(o);return ve.jsxs(ve.Fragment,{children:[ve.jsx("span",{"aria-hidden":!0,children:Array.from(h,(f,b)=>ve.jsx("span",{"data-glass-letter":"",style:{"--glass-c":b},children:f},b))},e.turn),ve.jsx("span",{className:"sr-only",children:h})]})}return ve.jsx("span",{"data-glass-in":"",style:{display:"inline-flex"},children:o},e.turn)}const qo="duration-[320ms] ease-[cubic-bezier(0.4,0,0.6,1)] motion-reduce:transition-none";function os({word:o,shown:e,keep:l=!1,children:d}){const h=Me.useRef(null),f=Me.useRef(null),[b,v]=Me.useState();if(Me.useLayoutEffect(()=>{const p=h.current,m=f.current;if(!p)return;const B=()=>{const D=parseFloat(getComputedStyle(p).width),U=m?parseFloat(getComputedStyle(m).width):0;D>0&&(U>0||!m)&&v(ae=>ae&&ae.word===D&&ae.icon===U?ae:{word:D,icon:U})};B();const A=new ResizeObserver(B);return A.observe(p),m&&A.observe(m),()=>A.disconnect()},[l]),l){const p=`max(var(--glass-open, 0), ${e?1:0})`;return ve.jsxs("span",{className:"inline-flex items-center",children:[d,ve.jsx("span",{"aria-hidden":!e,className:`block overflow-hidden transition-[width,opacity] ${qo}`,style:b?{width:`calc(${b.word}px * ${p})`,opacity:p}:{maxWidth:`calc(999px * ${p})`,opacity:p},children:ve.jsx("span",{ref:h,className:"block w-max ps-[var(--glass-gap,0.5em)] whitespace-nowrap",children:o})})]})}const C=b||e?"":"w-0",y=`col-start-1 row-start-1 transition-opacity ${qo}`;return ve.jsxs("span",{className:`relative grid items-center overflow-hidden transition-[width] ${qo}`,style:{width:b&&(e?b.word:b.icon)},children:[ve.jsx("span",{"aria-hidden":!e,className:`block ${y} ${C}`,style:{opacity:e?1:0},children:ve.jsx("span",{ref:h,className:"block w-max whitespace-nowrap",children:o})}),ve.jsx("span",{ref:f,"aria-hidden":e,className:`flex w-max items-center justify-self-start ${y}`,style:{opacity:e?0:1},children:d})]})}const Vo=new WeakSet;function as(o){const e=Ma();if(!e||Vo.has(o))return;Vo.add(o);const l=new Map;let d=0;e.drive(h=>{let f=!1;const b=o.querySelectorAll("[data-glass-host]");for(const v of o.matches("[data-glass-host]")?[o,...b]:b){const C=v.getBoundingClientRect(),y=`${C.left.toFixed(2)}|${C.top.toFixed(2)}|${C.width.toFixed(2)}|${C.height.toFixed(2)}`;y!==l.get(v)&&(l.set(v,y),v.dispatchEvent(new Event("glass-measure")),f=!0)}return d=f?0:d+h,d<.25&&o.isConnected?!0:(Vo.delete(o),!1)})}function Qa(){return ve.jsx("style",{href:"liquid-glass",precedence:"default",children:Ka})}function ss({material:o="clear",droplet:e="none",tint:l=.6,blur:d=0,backdrop:h,live:f=!1,slack:b=0,except:v,trigger:C,disabled:y=!1,swell:p=!0,pulse:m,pulseHold:B,pull:A=!0,restHeight:D,optics:U}){const ae=Me.useRef(null),re=Me.useRef(e),E=Math.max(0,typeof b=="number"?b:b.x??0),O=Math.max(0,typeof b=="number"?b:b.y??0),Se=typeof b=="object"&&!!b.fixedWidth,T=Me.useRef({tint:l,blur:d,optics:U,restHeight:D}),j=Me.useRef(null);Me.useEffect(()=>j.current?.(),[e,l,d,U,D]);const be=Me.useRef(null),se=Me.useRef(B);Me.useLayoutEffect(()=>{re.current=e,T.current={tint:l,blur:d,optics:U,restHeight:D},se.current=B},[e,l,d,U,D,B]);const ce=Me.useRef(null),st=Me.useRef(e);Me.useEffect(()=>{const $=st.current;st.current=e,$!==e&&$!=="none"&&e!=="none"&&ce.current?.()},[e]);const Ce=Me.useRef(m);return Me.useEffect(()=>{Object.is(Ce.current,m)||(Ce.current=m,be.current?.())},[m]),Me.useEffect(()=>{const $=ae.current,S=$?.parentElement,K=$?.getContext("2d"),J=y?null:Ma();if(!$||!S||!K||!J)return;const Re=o==="clear";let q=0,G=0,ne=!1,Ot=null,It=null,Lt=[1,1,1],Xe=[[1,1,1],[1,1,1]],$e=null,Ut=1,w=null,Yt=!1,nt=1,vo=!1,_e=!1,Wt=!1,Qe=!1,Xt=!1;const x={canvas:document.createElement("canvas"),ctx:null,key:"",at:0,stale:!0,fill:"",size:"",lx:0,ly:0,sx:0,sy:0,pinned:[],painted:[],pins:[],rigid:!1,ex:0,ey:0,a:1,d:1,e:0,f:0,box:{left:0,top:0,right:0,bottom:0},read:"",scrolled:!1,timer:0,near:void 0},jt={x:0,v:0},Ge={x:0,v:0},Mt={x:0,v:0},St={x:1,v:0},ee={x:0,v:0};let _=[];const He=[],yo=(V,it,ke,Le)=>{const tt=`${it.toFixed(1)}|${ke.toFixed(3)}|${Le.toFixed(3)}`;if(He[V]===tt)return;He[V]=tt;const Ae=_[V].el.style;Ae.setProperty("--glass-drop-x",`${it.toFixed(1)}px`),Ae.setProperty("--glass-drop-size",ke.toFixed(3)),Ae.setProperty("--glass-drop-out",Le.toFixed(3))};let Oe=0,oo=0;const ao=[];let qt=0,Vt=0,$t=0,Ye=!1;const so=()=>{Ye=!1,Qe?(Ge.v+=Xo.x,Mt.v+=Xo.y):$t=ma};let Ze=0,At=0,Mo="",ut="",So="";const ko=V=>{Mo!==V&&(Mo=V,V?S.style.setProperty("--glass-bend",V):S.style.removeProperty("--glass-bend"))},no=()=>1+2*ja/Math.max(q,1),fe={canvas:$,ctx:K,dirty:!0,visible:!1,button:p,get cursorLight(){return T.current.optics?.cursorLight!==!1},choices:T.current.optics?.pointerLight!==!1,pull:A&&p,grow:1,step:(V,it)=>{if(it){jt.x=Ge.x=Mt.x=jt.v=Ge.v=Mt.v=0,ee.x=ne&&re.current==="apart"?1:0,ee.v=0;for(const ct of ao)ct.x=ee.x,ct.v=0;return qt=ee.x?0:1,At=Qe?1:0,Vt=$t=Ze=0,Ye=!1,ko(""),St.x=1,fe.grow=1,nt!==1&&(fe.dirty=!0),nt=1,!1}const ke=Vt>0;Vt=Math.max(0,Vt-V);const Le=$t>0;$t=Math.max(0,$t-V);const tt=Qe||ke||Le?1:0,Ae=Wt||p&&fe.held===!0||ke,wt=Ae?Math.min(pa,no()):tt?Math.min(Ya,no()):1,Nt=yt(jt,Ae?1:0,Rt.press,V),dt=yt(Ge,tt,Rt.hoverX,V),ft=yt(Mt,tt,Rt.hoverY,V),Pt=yt(St,wt,Rt.press,V),ot=re.current==="apart"&&fe.visible&&!Wt,Qt=_.length>0;let lt=ne?yt(ee,ot?1:0,Qt?ot?Rt.budBody:Rt.budIn:ot?Rt.dropletOut:Rt.dropletIn,V):!1;oo=Qt&&ot?oo+V:0;for(let ct=0;ct<_.length;ct++){const Ie=ot&&oo>=Bt.wait+(ct?Bt.lead+(ct-1)*Bt.stagger:0);(yt(ao[ct]??={x:0,v:0},Ie?1:0,Ie?Rt.budOut:Rt.budIn,V)||ot&&!Ie)&&(lt=!0)}qt=W(qt+(ot?-1:1)*V*12),Ye&&(ot||ee.x<xa)&&so(),Ze=W(Ze+((ke?1:0)-Ze)*Math.min(1,V*(ke?Co.in:Co.out))),!ke&&Ze<.004&&(Ze=0),At=W(At+(tt-At)*Math.min(1,V*(tt>At?Co.even:Co.back)));const Fe=Ze*Co.amount*2*ga;ko(Ze?`${(1+Fe*(Ge.x-At)*G/Math.max(q,1)).toFixed(4)} ${(1+Fe*(Mt.x-At)).toFixed(4)}`:""),fe.grow=St.x;const bt=1-nt>.004;return nt=bt?nt+(1-nt)*Math.min(1,V*14):1,Nt||dt||ft||Pt||lt||ke||Le||Ye||Ze>0||bt||Re&&f&&fe.visible},lens:V=>{if(V){q=S.offsetWidth,G=S.offsetHeight;const F=getComputedStyle(S),H=z=>z.endsWith("%")?Math.min(q,G)*parseFloat(z)/100:parseFloat(z)||0,X=H(F.borderTopLeftRadius);Ot=X>=Math.min(q,G)/2-.5?null:X;const le=[X,H(F.borderTopRightRadius),H(F.borderBottomRightRadius),H(F.borderBottomLeftRadius)];It=Ot!==null&&le.some(z=>Math.abs(z-X)>.01)?le:null;const Q=ne,oe=re.current==="none"?[]:[...S.children].filter(z=>z.hasAttribute("data-glass-drop"));ne=oe.length>0,_=oe.length>1?oe.map(z=>({x:z.offsetLeft+S.clientLeft+z.offsetWidth/2-q/2,y:z.offsetTop+S.clientTop+z.offsetHeight/2-G/2,r:z.offsetWidth/2,el:z})).sort((z,Pe)=>z.x-Pe.x).slice(0,4):[],He.length=0,Oe=_.length?Math.max(0,q/2-(_[0].x-_[0].r-Math.max(0,_[1].x-_[1].r-_[0].x-_[0].r))):0,ne!==Q&&J.wake();const Z=J.resolveColor($a(S.parentElement));if(Lt=[Z[0],Z[1],Z[2]],Re){const z=T.current.optics,Pe=.2126*Lt[0]+.7152*Lt[1]+.0722*Lt[2],I=z?.tintColor||getComputedStyle(S).getPropertyValue("--glass-tint").trim()||(Pe>.5?"":z?.dark?.tintColor??""),Y=I?J.resolveColor(I):null,Ne=Y?[Y[0],Y[1],Y[2]]:Pe>.5?[1,1,1]:[0,0,0],ge=.2126*Ne[0]+.7152*Ne[1]+.0722*Ne[2]>.5?"light":"dark";S.dataset.glassTone!==ge&&(S.dataset.glassTone=ge),Yt=ge==="dark",Xe=[Ne,Ne];const Ue=Yt?{...z,...z?.dark}:z,me=Ue?.borderColor&&(Ue.borderAlpha??0)>0?J.resolveColor(Ue.borderColor):null;$e=me?[[me[0],me[1],me[2]],[me[0],me[1],me[2]]]:null,Ut=me?W((Ue?.borderAlpha??0)*me[3]):1;const Te=(Ue?.outlineAlpha??0)>0?J.resolveColor(Ue?.outlineColor||"#000000"):null;w=Te?{color:[Te[0],Te[1],Te[2]],alpha:W((Ue?.outlineAlpha??0)*Te[3])}:null,nt=1,_e=!0}else{const z="glassReady"in S.dataset,Pe=S.style.transition;S.style.transition="none",z&&delete S.dataset.glassReady;const I=getComputedStyle(S),Y=J.resolveColor(I.backgroundColor),Ne=I.borderTopStyle==="solid"&&parseFloat(I.borderTopWidth)||0,ge=J.resolveColor(I.borderTopColor),Ue=I.backgroundImage!=="none"||I.borderTopStyle!=="solid"&&I.borderTopStyle!=="none";z&&(S.dataset.glassReady="",getComputedStyle(S).backgroundColor),S.style.transition=Pe;const me=wo(Lt,[Y[0],Y[1],Y[2]],Y[3]),Te=Ne>0&&ge[3]>.02?wo(me,[ge[0],ge[1],ge[2]],ge[3]):null;vo=Ue||Y[3]<.02&&!Te;const de=_e?wo(Xe[0],Xe[1],nt):me,xe=_e&&$e?wo($e[0],$e[1],nt):Te??me,mt=_e&&(de.some((he,ze)=>Math.abs(he-me[ze])>.004)||!!$e!=!!Te);Xe=[de,me],$e=Te?[xe,Te]:null,nt=mt?0:1,_e=!0,mt&&J.wake()}}if(q<2||G<2)return null;if(vo)return Xt&&(Xt=!1,delete S.dataset.glassReady),null;const it=W(jt.x,-.12,1.15),ke=Math.max(.5,St.x),Le=Je(1,Math.min(pa,no()),it)/ke,tt=G*ga/ke,Ae=_.length>0,wt=ne?W(ee.x,0,Ae?1.2:1.06):0,Nt=Ae?Oe*wt:G*(1+qa)*wt,dt=Math.max(1,T.current.restHeight??G),ft=G/2*Le+tt*Mt.x,Pt=(q/2-G/2)*Le+tt*Je(Ge.x-Mt.x,Ge.x*.5,Ct(0,.15,wt)),ot=Ae?Math.ceil((_[_.length-1].x-(q/2-Oe))*Bt.overshoot)+2:0,Qt=Math.max(q/2*Le+tt*Ge.x,!Ae&&wt>.001?Pt+ft:0),lt=fe.pulled?.sx??1,Fe=fe.pulled?.sy??1,bt=lt===1&&Fe===1?0:Math.max(q,G)<=we.smallUntil?we.smallStretchMax:we.stretchMax,ct=p?Math.ceil(ya(G)/4)+3:0,Ie=T.current.optics,ue=(Ie?.shadow??1)>0,Zt=(p?34:34*.6)*Math.max(.05,Ie?.shadowSoftness??1)*1.5,Do=((p?22:22*.5)*Math.max(0,Ie?.shadowOffset??1)*1.6+Zt)/Lo,pe=ue&&(Ie?.shadowSoftness??1)>1?Math.ceil(dt*Zt/Lo)+8:0,co=Ie?.bendMode!=="bezel"?0:Ie.bendDepth===void 0?Math.min(.3*Math.min(q,G),36):W(Ie.bendDepth)*Math.min(q,G)/2,_t=co>0?{depth:co,bend:(Ie?.refraction??2)*.5*co,zoom:Ie?.zoom,split:.2*Math.max(0,Ie?.dispersion??.6),shine:Ie?.rimShine}:void 0,ho=_t&&_t.bend<0?Math.ceil(-_t.bend)+2:0,Ee=Math.max(8,Math.ceil(Qt*(1+bt)-q/2+2),ct,ot,pe,ho),uo=Math.max(10,Math.ceil(ft*(1+bt)-G/2+2),ct,Math.ceil(pe/3),ho),vt=Math.max(ue?Math.round(dt*Math.max(.8,Do+.08)+4)+(pe?8:0):uo,ho),je=uo+(E>0||O>0?(Yo-(Math.ceil(G)+uo+vt)%Yo)%Yo:0),fo=E>0&&!Se?(jo-(Math.ceil(q)+2*Ee)%jo)%jo:0,Ro=`${Ee+q/2}px ${je+G/2}px`,t=lt===1&&Fe===1?"":`${(1/lt).toFixed(6)} ${(1/Fe).toFixed(6)}`;(t!==ut||t&&Ro!==So)&&($.style.transformOrigin=So=Ro,$.style.scale=ut=t);const a=S.getBoundingClientRect(),r=W(jt.x),i=dt/Lo,s=Je(Lo*.42,62,r),n=Ot===null?999:Ot*(ft/(G/2)),c=It?It.map(F=>F*(ft/(G/2))):void 0,{tint:g,blur:M,optics:u}=T.current,k=Math.max(W(u?.light??1,0,3),1e-4),N=G*.34*Fe*Ct(0,.15,wt)*(1-Ct(.8,1,wt)),L=Math.hypot(ft*Fe,Nt*Le*lt/2)-ft*Fe,P=Ae?_.flatMap((F,H)=>{const X=Math.min(ao[H]?.x??0,1+Bt.overshoot),le=Je(Bt.seed,1,Ct(0,Math.min(1,Bt.grown+H*Bt.grownStep),X)),Q=Je(Je(_[0].x,F.x,W(Bt.from)),F.x,X);if(yo(H,Q-F.x,le,W(X)),X<=.001)return[];const oe=dt*Bt.softness*Ct(0,.15,X)*(1-Ct(.8,1,X));return[{x:Q,y:F.y,r:F.r*le,k:oe*(1-.6*qt)}]}):void 0;return{left:-Ee-S.clientLeft,top:-je-S.clientTop,width:q+2*Ee+fo,height:G+je+vt,unit:i,cx:Ee+q/2,cy:je+G/2,hx:((q/2-Nt/2)*Le+tt*Ge.x)*lt,hy:ft*Fe,radius:n,corners:c,bodyX:-Nt/2*Le*lt,droplets:P,droplet:!Ae&&wt>.001?{x:Pt*lt,r:ft*Fe,k:Je(N,Math.min(N,4*L),qt)}:void 0,bevel:(Ot===null?s:Math.min(s,n/i*1.2))*Math.max(.05,u?.bevel??1),band:Ot===null||ne?void 0:s*.35*Math.max(.05,u?.bendDepth??1),shadow:.12*Je(.55,1,r)*Math.max(0,u?.shadow??1)/k,shadowSoftness:34*Je(.6,1,r)*Math.max(.05,u?.shadowSoftness??1),shadowOffset:22*Je(.5,1,r)*Math.max(0,u?.shadowOffset??1),shadowFlush:u?.shadowFlush,strength:k,tune:u&&{rim:u.rim,rimWidth:u.rimWidth,fresnel:u.fresnel,inner:u.inner,reflection:u.reflection,caustic:u.caustic,mirror:u.mirror,bendCurve:u.bendCurve,bendDepth:u.bendDepth,saturation:u.saturation,frostEdge:u.frostEdge},color:wo(Xe[0],Xe[1],nt),border:$e?wo($e[0],$e[1],nt):void 0,borderAlpha:Re?Ut:void 0,borderWidth:Re?u?.borderWidth:void 0,outline:Re&&w?{...w,width:Math.max(0,u?.outlineWidth??1)}:void 0,surface:Lt,edgeClear:.2,cursorLight:u?.cursorLight??!0,pointerLight:u?.pointerLight??!0,reflection:Re?{height:dt,live:f,paint:(F,H)=>{const X=S.getBoundingClientRect(),le={left:X.left+(X.width-q)/2-Ee,top:X.top+(X.height-G)/2-je,width:q+2*Ee+fo,height:G+je+vt};za(F,(h?S.closest(h):null)??document.body,le,H,{skip:Q=>Q===S||Q.hasAttribute("data-glass-skip")||!!v&&Q.matches(v),onStale:et})}}:void 0,refraction:Re?{paint:F=>{F.translate(Ee,je);const H=Wa(Lt),X=H!==x.fill;x.fill=H,F.fillStyle=H,F.fillRect(-Ee,-je,q+2*Ee+fo,G+je+vt);const le=(h?S.closest(h):null)??document.body,Q=S.getBoundingClientRect(),oe=Q.left+(Q.width-q)/2,Z=Q.top+(Q.height-G)/2,z=F.canvas,Pe=`${z.width}:${z.height}:${Math.round(oe*2)}:${Math.round(Z*2)}:${Math.round(scrollX)}:${Math.round(scrollY)}`,I=performance.now();x.ctx||(x.ctx=x.canvas.getContext("2d"));const Y={left:oe-Ee,top:Z-je,right:oe+q+Ee,bottom:Z+G+vt},Ne=oe-x.lx+scrollX-x.sx,ge=Z-x.ly+scrollY-x.sy,Ue=x.pinned.filter(De=>{const ye=De.getBoundingClientRect();return ye.width>0&&ye.height>0&&ye.right>Y.left&&ye.left<Y.right&&ye.bottom>Y.top&&ye.top<Y.bottom}),me=scrollX===x.sx&&scrollY===x.sy?Ue.every(De=>x.painted.includes(De)):x.rigid&&!Ue.length&&!x.pins.some(De=>De.right>Ne-Ee&&De.left<Ne+q+Ee&&De.bottom>ge-je&&De.top<ge+G+vt),Te=!f&&me&&x.size===`${z.width}:${z.height}`&&Math.abs(Ne)<.05&&Math.abs(ge)<.05,de=F.getTransform(),xe=Pe!==x.key,mt=!f&&x.ex+x.ey>0&&me&&de.a===x.a&&de.d===x.d&&Ne-Ee>x.box.left-.05&&ge-je>x.box.top-.05&&Ne+q+Ee<x.box.right+.05&&ge+G+vt<x.box.bottom+.05,he=x.scrolled;x.scrolled=!1,x.near!==fe.near&&(x.near=fe.near,x.stale=!0);const ze=I-x.at>(f?12:120),po=Te&&he,We=!!x.ctx&&(x.stale||(mt?X:xe&&!Te||ze&&!po));if(clearTimeout(x.timer),x.timer=0,x.ctx&&We){x.stale=!1,x.key=Pe,x.at=I,x.size=`${z.width}:${z.height}`,x.lx=oe,x.ly=Z,x.sx=scrollX,x.sy=scrollY;const De=f?0:E,ye=f?0:O,ie=Math.round(De*de.a),xt=Math.round(ye*de.d);x.ex=ie,x.ey=xt,x.a=de.a,x.d=de.d,x.e=de.e,x.f=de.f,x.box={left:-Ee-De,top:-je-ye,right:q+Ee+De,bottom:G+vt+ye};const to={left:Y.left-De,top:Y.top-ye,right:Y.right+De,bottom:Y.bottom+ye};(x.canvas.width!==z.width+2*ie||x.canvas.height!==z.height+2*xt)&&(x.canvas.width=z.width+2*ie,x.canvas.height=z.height+2*xt);const pt=x.ctx;pt.setTransform(1,0,0,1,0,0),pt.clearRect(0,0,x.canvas.width,x.canvas.height),pt.setTransform(de.a,de.b,de.c,de.d,de.e+ie,de.f+xt);const kt={pinned:[],touched:!1,loose:!1};va(pt,le,{origin:{left:oe,top:Z},region:to,pinnedIn:Y,skip:Et=>Et===S||Et.hasAttribute("data-glass-skip")||!!fe.near?.includes(Et)||!!v&&Et.matches(v),onStale:()=>{x.stale=!0,fe.dirty=!0,J.wake()},found:kt}),x.pinned=kt.pinned,x.rigid=!kt.loose,x.painted=[],x.pins=[];for(const Et of kt.touched?kt.pinned:[]){const Be=Et.getBoundingClientRect();Be.width>0&&Be.height>0&&Be.right>Y.left&&Be.left<Y.right&&Be.bottom>Y.top&&Be.top<Y.bottom&&(x.painted.push(Et),x.pins.push({left:Be.left-oe,top:Be.top-Z,right:Be.right-oe,bottom:Be.bottom-Z}))}}F.save(),F.setTransform(1,0,0,1,0,0);const eo=mt&&!We,Oo=eo?-Math.round(x.ex+x.a*Ne+x.e-de.e):-x.ex,go=eo?-Math.round(x.ey+x.d*ge+x.f-de.f):-x.ey;F.drawImage(x.canvas,Oo,go),F.restore(),(eo?!Te||!he&&I-x.at>$o.after:po&&ze&&!We)&&Va(De=>x.timer=De,()=>{x.stale=!0,fe.repaint=!0,J.wake()});const mo=`${z.width}:${z.height}:${Oo}:${go}`,Bo=mo!==x.read;return x.read=mo,eo&&Bo&&(Sa=I),We||X||Bo},refract:Je(44,37,r)*Math.max(0,u?.refraction??1),magnify:Math.max(0,u?.magnify??0),dispersion:Math.max(0,u?.dispersion??.12),blurCenter:Math.max(0,u?.clearBlur??.35),blurEdge:Math.max(0,u?.clearBlurEdge??2.2),frost:W(Yt?u?.dark?.tint??g:g),blur:M,blurMix:u?.frostMix,radial:u?.bendMode==="radial"?.065*Math.max(0,u?.refraction??1):void 0,bezel:_t}:void 0,screenX:a.left+a.width/2,screenY:a.top+a.height/2,scale:a.width/Math.max(q*lt,.001)}},drawn:()=>{Xt||(Xt=!0,S.dataset.glassReady="")},lost:()=>{delete S.dataset.glassReady,fe.grow=1}},Eo=()=>S.matches(":disabled, [aria-disabled='true']"),et=()=>{fe.dirty=!0,J.wake()};j.current=et,ce.current=()=>{!p||S.matches(":disabled")||(ne&&re.current==="merged"&&ee.x>=xa?Ye=!0:so(),et())},be.current=()=>{!p||S.matches(":disabled")||(Qe&&(Ge.v+=Xo.x,Mt.v+=Xo.y),Vt=Math.max(0,se.current??ma),J.light(fe),et())},Jo.set(S,()=>{J.light(fe),et()});const ro=()=>Jo.delete(S),To=()=>{!p||Eo()||(Wt=!0,J.wake())},io=()=>{Wt=!1,J.wake()},Ft=V=>{!p||V.pointerType!=="mouse"||Eo()||(Qe=!0,et())},lo=()=>{Wt=!1,Qe=!1,et()},rt=(C?S.closest(C):null)??S;rt!==S&&(fe.pressArea=rt),rt.addEventListener("pointerdown",To),rt.addEventListener("pointerup",io),rt.addEventListener("pointercancel",io),rt.addEventListener("pointerenter",Ft),rt.addEventListener("pointerleave",lo);const gt=new IntersectionObserver(([V])=>{fe.visible=V.isIntersecting,et()});gt.observe(S);const Kt=new ResizeObserver(et);Kt.observe(S),S.addEventListener("glass-measure",et);const Jt=new MutationObserver(et);Jt.observe(S,{childList:!0,attributes:!0,attributeFilter:["class","disabled","aria-pressed","aria-checked","aria-selected","aria-expanded","data-state"]});const zo=V=>{const it=V.target instanceof Element?V.target:null;if(!it)x.scrolled=!0;else if(it.contains(S))x.stale=!0;else{const ke=it.getBoundingClientRect(),Le=$.getBoundingClientRect();if(!(ke.right>Le.left&&ke.left<Le.right&&ke.bottom>Le.top&&ke.top<Le.bottom))return}fe.repaint=!0,J.wake()};return Re&&addEventListener("scroll",zo,{passive:!0,capture:!0}),J.add(fe),()=>{J.remove(fe),clearTimeout(x.timer),K.clearRect(0,0,$.width,$.height),gt.disconnect(),Kt.disconnect(),S.removeEventListener("glass-measure",et),Jt.disconnect(),removeEventListener("scroll",zo,{capture:!0}),rt.removeEventListener("pointerdown",To),rt.removeEventListener("pointerup",io),rt.removeEventListener("pointercancel",io),rt.removeEventListener("pointerenter",Ft),rt.removeEventListener("pointerleave",lo),delete S.dataset.glassReady,delete S.dataset.glassTone,S.style.removeProperty("--glass-bend");for(const V of _)for(const it of["--glass-drop-x","--glass-drop-size","--glass-drop-out"])V.el.style.removeProperty(it);$.style.scale="",j.current=null,be.current=null,ce.current=null,ro()}},[o,h,f,E,O,Se,v,C,y,p,A]),ve.jsxs(ve.Fragment,{children:[ve.jsx(Qa,{}),ve.jsx("canvas",{ref:ae,"aria-hidden":!0,style:{position:"absolute",zIndex:-1,maxWidth:"none",pointerEvents:"none",width:0,height:0}})]})}export{Ka as GLASS_CSS,qo as GLASS_REVEAL,ss as GlassLayer,os as GlassReveal,Qa as GlassStyles,Ja as GlassSwap,ss as default,as as followGlass,es as lightGlass,ts as useGlassTempo,Va as whenSettled};
