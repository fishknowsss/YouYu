import{r as Se,j as ye}from"./react-md25gS4K.js";const ko=o=>!!o&&o!=="transparent"&&!/rgba\(.*,\s*0\)$/.test(o)&&!/\/\s*0\)$/.test(o);function Wt(o,e){const c=[];let u=0,h=0;for(let d=0;d<o.length;d++){const v=o[d];v==="("?u++:v===")"?u--:v===e&&u===0&&(c.push(o.slice(h,d)),h=d+1)}return c.push(o.slice(h)),c.map(d=>d.trim()).filter(Boolean)}const To=(o,e)=>o.endsWith("%")?e*parseFloat(o)/100:parseFloat(o)||0;function lo(o,e){if(!o)return e/2;const c=/^calc\(([-\d.]+)% ([+-]) ([\d.]+)px\)$/.exec(o);return c?e*Number(c[1])/100+(c[2]==="-"?-1:1)*Number(c[3]):/^-?[\d.]/.test(o)?To(o,e):o==="left"||o==="top"?0:o==="right"||o==="bottom"?e:e/2}function Vo(o,e,c){let[u,h,d,v]=Wt(o," ");return v?[u==="right"?e-lo(h,e):lo(h,e),d==="bottom"?c-lo(v,c):lo(v,c)]:((u==="top"||u==="bottom"||h==="left"||h==="right")&&([u,h]=[h,u]),[lo(u,e),lo(h,c)])}const Jo=new WeakMap;function ho(o,e=""){const c=Jo.get(o);if(c&&c.key===e)return c.ok;let u=!1;try{const h=document.createElement("canvas");h.width=h.height=1;const d=h.getContext("2d",{willReadFrequently:!0});d&&(d.drawImage(o,0,0,1,1),d.getImageData(0,0,1,1),u=!0)}catch{}return Jo.set(o,{key:e,ok:u}),u}const Uo=new WeakMap;function Ko(o,e){if(o.complete)return o.naturalWidth>0;if(!e)return!1;let c=Uo.get(o);if(!c){const u=c=new Set;Uo.set(o,u),o.addEventListener("load",()=>{Uo.delete(o),u.forEach(h=>h())},{once:!0})}return c.add(e),!1}const wa=o=>{try{const e=new URL(o,location.href);return e.protocol==="data:"||e.protocol==="blob:"||e.origin===location.origin}catch{return!1}},Po=new Map;function fa(o){let e=Po.get(o);return e||(Po.size>200&&Po.clear(),e=new Image,wa(o)||(e.crossOrigin="anonymous"),e.decoding="async",e.src=o,Po.set(o,e)),e}function Qo(o,e,c,u,h,d,v){const y=v.objectFit;let C=h.w,M=h.h;if(y!=="fill"){const A=Math.min(h.w/c,h.h/u),z=y==="cover"?Math.max(h.w/c,h.h/u):y==="none"?1:y==="scale-down"?Math.min(1,A):A;C=c*z,M=u*z}const[p,m]=Vo(v.objectPosition,h.w-C,h.h-M),B=d>0||C>h.w+.5||M>h.h+.5;B&&(o.save(),o.beginPath(),o.roundRect(h.x,h.y,h.w,h.h,d),o.clip()),o.drawImage(e,h.x+p,h.y+m,C,M),B&&o.restore()}const Zo=new WeakMap;let ea=!1;function ba(o,e,c,u,h,d){if(ea)return;const v=`${c}|${d}|${Math.round(u.w)}x${Math.round(u.h)}`;let y=Zo.get(e);if(!y||y.key!==v){const C=e.cloneNode(!0),M=[e,...e.querySelectorAll("*")],p=[C,...C.querySelectorAll("*")];M.forEach((B,A)=>{const z=getComputedStyle(B),I=p[A];I.removeAttribute("class"),I.style.fill=z.fill,I.style.stroke=z.stroke,I.style.animation="none"}),C.setAttribute("xmlns","http://www.w3.org/2000/svg"),C.setAttribute("width",String(u.w)),C.setAttribute("height",String(u.h)),C.style.color=c;const m=new Image;m.src=`data:image/svg+xml;charset=utf-8,${encodeURIComponent(new XMLSerializer().serializeToString(C))}`,y={key:v,image:m},Zo.set(e,y)}Ko(y.image,h)&&(ho(y.image)?o.drawImage(y.image,u.x,u.y,u.w,u.h):ea=!0)}function ta(o,e){const c=[];for(const u of o){const h=Wt(u," "),d=[];for(;h.length&&/^-?[\d.]+(%|px)$/.test(h[h.length-1]);)d.unshift(h.pop());if(!h.length)continue;const v=h.join(" ").replace(/currentcolor/gi,e);d.length||c.push({color:v,at:null,px:!1});for(const y of d)c.push({color:v,at:parseFloat(y),px:y.endsWith("px")})}return c.length>1?c:null}function va(o,e){const c=/^url\((['"]?)(.*)\1\)$/.exec(o);if(c)return{kind:"url",src:c[2]};const u=/^(repeating-)?(linear|radial)-gradient\(([\s\S]*)\)$/.exec(o);if(!u)return null;const h=!!u[1],d=Wt(u[3],","),v=d[0]??"",y=v.replace(/\bin\s+[\w-]+(\s+\w+\s+hue)?/i,"").trim(),C=y===""&&v!=="";if(u[2]==="linear"){let z=Math.PI,I="",oe=C;if(/^to\s/.test(y)){const T=/top/.test(y)?"t":/bottom/.test(y)?"b":"",D=/left/.test(y)?"l":/right/.test(y)?"r":"";T&&D?I=T+D:z={t:0,r:Math.PI/2,b:Math.PI,l:Math.PI*1.5}[T||D]??Math.PI,oe=!0}else if(/^-?[\d.]+(deg|grad|rad|turn)$/.test(y)){const T=parseFloat(y);z=y.endsWith("turn")?T*Math.PI*2:y.endsWith("grad")?T*Math.PI/200:y.endsWith("rad")?T:T*Math.PI/180,oe=!0}const re=ta(oe?d.slice(1):d,e);return re&&{kind:"linear",repeating:h,stops:re,angle:z,corner:I}}const M=C||/^(circle|ellipse|closest-|farthest-|at\s|-?[\d.]+(px|%))/.test(y),[p="",m="center"]=M?y.split(/\s*\bat\s+/):[],B=p.match(/-?[\d.]+(px|%)/g)??[],A=ta(M?d.slice(1):d,e);return A&&{kind:"radial",repeating:h,stops:A,circle:/circle/.test(p)||B.length===1,extent:/(closest|farthest)-(side|corner)/.exec(p)?.[0]??"farthest-corner",size:B,at:m}}const zo=new Map;function ya(o){const e=o.backgroundImage,c=/currentcolor/i.test(e)?`${e}|${o.color}`:e;let u=zo.get(c);return u||(zo.size>300&&zo.clear(),u=Wt(e,",").map(h=>va(h,o.color)),zo.set(c,u)),u}function oa(o){const e=/^rgba?\(\s*([\d.]+)\s*,\s*([\d.]+)\s*,\s*([\d.]+)/.exec(o);if(e)return`rgba(${e[1]}, ${e[2]}, ${e[3]}, 0)`;const c=/^([a-z-]+\([^/)]+?)\s*(\/[^)]*)?\)$/.exec(o);return c?`${c[1]} / 0)`:o}function aa(o,e,c,u=1){const h=o.map(p=>p.at===null?null:p.px?p.at/Math.max(e,1e-6):p.at/100);h[0]===null&&(h[0]=0),h[h.length-1]===null&&(h[h.length-1]=1);for(let p=1;p<h.length;p++){if(h[p]===null){let m=p;for(;h[m]===null;)m++;const B=h[p-1],A=Math.max(h[m],B);for(let z=p;z<m;z++)h[z]=B+(A-B)*(z-p+1)/(m-p+1)}h[p]=Math.max(h[p],h[p-1])}let d=[];o.forEach((p,m)=>{const B=h[m],A=o[m-1],z=o[m+1],I=!ko(p.color),oe=I&&!!A&&ko(A.color),re=I&&!!z&&ko(z.color);oe&&d.push([B,oa(A.color)]),re&&d.push([B,oa(z.color)]),!oe&&!re&&d.push([B,p.color])});let v=d[0][0],y=d[d.length-1][0];const C=y-v;if(c&&C>1e-4){const p=Math.floor(-v/C),m=Math.ceil((u-v)/C)-p;if(m>200)return null;const B=d;d=[];for(let A=p;A<p+m;A++)for(const[z,I]of B)d.push([z+A*C,I]);v+=p*C,y=v+m*C}const M=Math.max(y-v,.02/Math.max(e,1e-6));return{from:v,to:v+M,stops:d.map(([p,m])=>[Math.min(1,Math.max(0,(p-v)/M)),m])}}function Ma(o,e,c,u){if(e.kind==="linear"){let z=e.angle;if(e.corner){const V=Math.atan2(u,c);z={tr:V,br:Math.PI-V,bl:Math.PI+V,tl:-V}[e.corner]??V}const I=Math.sin(z),oe=Math.cos(z),re=Math.abs(c*I)+Math.abs(u*oe),T=aa(e.stops,re,e.repeating);if(!T)return;const D=V=>c/2+I*re*(V-.5),ke=V=>u/2-oe*re*(V-.5),R=o.createLinearGradient(D(T.from),ke(T.from),D(T.to),ke(T.to));for(const[V,Me]of T.stops)R.addColorStop(V,Me);o.fillStyle=R,o.fillRect(0,0,c,u);return}const[h,d]=Vo(e.at,c,u),v=[Math.abs(h),Math.abs(c-h)],y=[Math.abs(d),Math.abs(u-d)],C=e.extent.startsWith("closest")?Math.min:Math.max;let M=C(...v),p=C(...y);if(e.size.length?(M=To(e.size[0],c),p=e.size[1]?To(e.size[1],u):M):e.circle?M=p=e.extent.endsWith("corner")?Math.hypot(M,p):C(M,p):e.extent.endsWith("corner")&&(M*=Math.SQRT2,p*=Math.SQRT2),M<.01||p<.01)return;const m=aa(e.stops,M,e.repeating,Math.hypot(Math.max(...v)/M,Math.max(...y)/p));if(!m)return;const B=Math.max(0,M*m.from),A=o.createRadialGradient(0,0,B,0,0,Math.max(M*m.to,B+.001));for(const[z,I]of m.stops)A.addColorStop(z,I);o.save(),o.translate(h,d),o.scale(1,p/M),o.fillStyle=A,o.fillRect(-h,-d*M/p,c,u*M/p),o.restore()}function Sa(o,e,c,u,h){const d=ya(e),v=Wt(e.backgroundSize,","),y=Wt(e.backgroundPosition,","),C=Wt(e.backgroundRepeat,",");for(let M=d.length-1;M>=0;M--){const p=d[M];if(!p)continue;let m=null,B=c.w,A=c.h;if(p.kind==="url"){if(m=fa(p.src),!Ko(m,h)||!ho(m))continue;B=m.naturalWidth,A=m.naturalHeight}const z=v[M%v.length]??"auto";if(z==="cover"||z==="contain"){const $=(z==="cover"?Math.max:Math.min)(c.w/B,c.h/A);B*=$,A*=$}else{const[$="auto",S="auto"]=Wt(z," "),K=B/A;$!=="auto"&&(B=To($,c.w)),S!=="auto"&&(A=To(S,c.h)),m&&$!=="auto"&&S==="auto"&&(A=B/K),m&&$==="auto"&&S!=="auto"&&(B=A*K)}if(!(B>=.5&&A>=.5))continue;const[I,oe]=Vo(y[M%y.length]??"0% 0%",c.w-B,c.h-A),re=C[M%C.length]??"repeat",[T,D=T]=re.split(" "),ke=re!=="repeat-y"&&T!=="no-repeat",R=re!=="repeat-x"&&D!=="no-repeat",V=c.x+I,Me=c.y+oe,le=ke?Math.floor((u.x-V)/B):0,he=ke?Math.floor((u.x+u.w-V-.01)/B):0,ot=R?Math.floor((u.y-Me)/A):0,Ne=R?Math.floor((u.y+u.h-Me-.01)/A):0;if(!((he-le+1)*(Ne-ot+1)>400))try{for(let $=ot;$<=Ne;$++)for(let S=le;S<=he;S++)o.save(),o.translate(V+S*B,Me+$*A),m?o.drawImage(m,0,0,B,A):Ma(o,p,B,A),o.restore()}catch{o.restore()}}}function ka(o,e,c,u,h,d,v,y){const C=e.textContent??"";let M=C.replace(/\s+/g," ").trim();if(!M)return;y.selectNodeContents(e);const p=[...y.getClientRects()].filter(D=>D.width>.5);if(!p.some(v))return;const m=c.textTransform;m==="uppercase"?M=M.toLocaleUpperCase(d):m==="lowercase"?M=M.toLocaleLowerCase(d):m==="capitalize"&&(M=M.replace(/(^|\s)(\S)/g,(D,ke,R)=>ke+R.toUpperCase()));const B=c.direction==="rtl";o.font=`${c.fontStyle} ${c.fontWeight} ${c.fontSize} ${c.fontFamily}`,"letterSpacing"in o&&(o.letterSpacing=c.letterSpacing==="normal"?"0px":c.letterSpacing),o.direction=B?"rtl":"ltr",o.textAlign="left",o.fillStyle=c.color,o.textBaseline="alphabetic";const A=o.measureText("Hgİş"),z=A.fontBoundingBoxAscent,I=A.fontBoundingBoxDescent,oe=o.measureText(" ").width,re=M.split(" ");let T=0;p.forEach((D,ke)=>{let R="";if(ke===p.length-1)R=re.slice(T).join(" ");else for(;T<re.length;){const le=R?`${R} ${re[T]}`:re[T];if(R&&o.measureText(le).width>D.width+1)break;R=le,T++}if(!R||!v(D))return;const V=ke===0&&!B&&/^\s/.test(C)&&D.width-o.measureText(R).width>oe*.5?oe:0,Me=D.top-h+(D.height-(z+I))/2+z;o.fillText(R,D.left-u+V,Me)})}let Ct;function Ea(o,e,c,u){const h=o.getTransform(),d=h.a,v=h.d,y=Math.max(0,Math.floor(e.x*d+h.e)),C=Math.max(0,Math.floor(e.y*v+h.f)),M=Math.min(o.canvas.width,Math.ceil((e.x+e.w)*d+h.e))-y,p=Math.min(o.canvas.height,Math.ceil((e.y+e.h)*v+h.f))-C;if(M<1||p<1)return;const m=Math.ceil(u*d*3);Ct??=document.createElement("canvas"),Ct.width=M+2*m,Ct.height=p+2*m;const B=Ct.getContext("2d");B&&(B.imageSmoothingEnabled=!1,B.drawImage(o.canvas,y,C,M,p,m,m,M,p),B.drawImage(Ct,m,m,1,p,0,m,m,p),B.drawImage(Ct,m+M-1,m,1,p,m+M,m,m,p),B.drawImage(Ct,0,m,M+2*m,1,0,0,M+2*m,m),B.drawImage(Ct,0,m+p-1,M+2*m,1,0,m+p,M+2*m,m),o.save(),o.beginPath(),o.roundRect(e.x,e.y,e.w,e.h,c),o.clip(),o.setTransform(1,0,0,1,0,0),o.globalAlpha=1,o.clearRect(y,C,M,p),o.filter=`blur(${u*d}px)`,o.drawImage(Ct,y-m,C-m),o.restore())}function Ta(o,e){const c=o.position!=="static",u=(c||e)&&o.zIndex!=="auto"&&parseInt(o.zIndex,10)||0;return u?[u<0?0:3,u]:[c||o.opacity!=="1"||o.transform!=="none"||o.filter!=="none"||o.isolation==="isolate"||(o.backdropFilter||"none")!=="none"?2:1,0]}function Ra(o,e){if(!o||o==="none")return null;const c=/^path\((?:[a-z-]+\s*,\s*)?["'](.*)["']\)$/s.exec(o);if(c){const I=new Path2D;return I.addPath(new Path2D(c[1]),new DOMMatrix().translate(e.x,e.y)),I}const u=/^inset\((.*)\)$/s.exec(o);if(!u)return null;const[h,d=""]=u[1].split(/\s+round\s+/),v=(I,oe)=>I.endsWith("%")?parseFloat(I)/100*oe:parseFloat(I)||0,y=h.trim().split(/\s+/),C=v(y[0],e.h),M=v(y[1]??y[0],e.w),p=v(y[2]??y[0],e.h),m=v(y[3]??y[1]??y[0],e.w),B=Math.max(0,e.w-m-M),A=Math.max(0,e.h-C-p),z=new Path2D;return z.roundRect(e.x+m,e.y+C,B,A,Math.min(d?v(d.trim().split(/\s+/)[0],Math.min(B,A)):0,B/2,A/2)),z}const sa=o=>o.width<=0||o.height<=0||o.width<=1&&o.height<=1;let Wo;function Ba(o){if(Wo?.of===o)return Wo.is;let e;try{e=Intl.getCanonicalLocales(o)[0]}catch{}return Wo={of:o,is:e},e}function pa(o,e,c){const{origin:u,region:h,pinnedIn:d,skip:v,onStale:y,cacheKey:C=document.documentElement.className,found:M}=c,p=u.left,m=u.top,B=[],A=T=>!h||T.right>h.left&&T.left<h.right&&T.bottom>h.top&&T.top<h.bottom,z=Ba(document.documentElement.lang),I=document.createRange(),oe=(T,D,ke=!1,R=getComputedStyle(T),V)=>{if(v?.(T)||R.display==="none"||R.visibility==="hidden")return;const Me=D*Number(R.opacity);if(Me<.01)return;if(!ke&&T!==e&&(R.position==="fixed"||R.position==="sticky")){B.push({element:T,opacity:D}),M?.pinned.push(T);return}const le=()=>{const $=/flex|grid/.test(R.display),S=[];for(const K of T.childNodes){if(!(K instanceof Element)){S.push({node:K,childStyle:null,layer:1,z:0});continue}const J=getComputedStyle(K);let Le;if(J.position!=="fixed"&&J.position!=="sticky"&&J.display!=="contents"&&(Le=K.getBoundingClientRect(),sa(Le)||!A(Le)))continue;const[H,_]=Ta(J,$);S.push({node:K,childStyle:J,layer:H,z:_,rect:Le})}S.sort((K,J)=>K.layer-J.layer||K.z-J.z);for(const{node:K,childStyle:J,rect:Le}of S)J?oe(K,Me,!1,J,Le):K.nodeType===Node.TEXT_NODE&&(o.globalAlpha=Me,ka(o,K,R,p,m,z,A,I))};if(R.display==="contents"){le();return}const he=V??T.getBoundingClientRect();if(sa(he)||!A(he))return;if(M){if(ke)M.touched=!0;else if(!M.loose){const $=T.style;M.loose=R.animationName!=="none"||R.backgroundImage!=="none"&&R.backgroundAttachment.includes("fixed")||!!$&&!!($.transform||$.translate||$.rotate||$.scale)}}const ot={x:he.left-p,y:he.top-m,w:he.width,h:he.height},Ne=Ra(R.clipPath,ot);Ne&&(o.save(),o.clip(Ne));try{re(T,R,he,ot,Me,le)}finally{Ne&&o.restore()}},re=(T,D,ke,R,V,Me)=>{const le=Math.min(parseFloat(D.borderTopLeftRadius)||0,ke.width/2,ke.height/2),he=/blur\(([\d.]+)px\)/.exec(D.backdropFilter);he&&Ea(o,R,le,Number(he[1])),o.globalAlpha=V;const ot=D.backgroundClip!=="text";if(ot&&ko(D.backgroundColor)&&(o.beginPath(),o.roundRect(R.x,R.y,R.w,R.h,le),o.fillStyle=D.backgroundColor,o.fill()),ot&&D.backgroundImage!=="none"){const S={...R};h&&(S.x=Math.max(R.x,h.left-p),S.y=Math.max(R.y,h.top-m),S.w=Math.min(R.x+R.w,h.right-p)-S.x,S.h=Math.min(R.y+R.h,h.bottom-m)-S.y);const K=D.backgroundAttachment.includes("fixed")?{x:-p,y:-m,w:innerWidth,h:innerHeight}:R;o.save(),o.beginPath(),o.roundRect(R.x,R.y,R.w,R.h,le),o.clip(),Sa(o,D,K,S,y),o.restore()}const Ne=parseFloat(D.borderTopWidth)||0;if(Ne>0&&D.borderTopStyle!=="none"&&ko(D.borderTopColor)&&(o.beginPath(),o.roundRect(R.x+Ne/2,R.y+Ne/2,R.w-Ne,R.h-Ne,Math.max(0,le-Ne/2)),o.lineWidth=Ne,o.strokeStyle=D.borderTopColor,o.setLineDash(D.borderTopStyle==="dashed"?[4,3]:[]),o.stroke(),o.setLineDash([])),T instanceof SVGSVGElement){ba(o,T,D.color,R,y,C);return}if(T instanceof HTMLCanvasElement){T.width&&T.height&&ho(T)&&o.drawImage(T,R.x,R.y,R.w,R.h);return}if(T instanceof HTMLImageElement){const S=T.currentSrc||T.src;if(!S)return;const K=T.complete&&T.naturalWidth&&ho(T,S)?T:fa(S);Ko(K,y)&&ho(K,S)&&Qo(o,K,K.naturalWidth,K.naturalHeight,R,le,D);return}if(T instanceof HTMLVideoElement){T.readyState>=2&&T.videoWidth&&ho(T,T.currentSrc)&&Qo(o,T,T.videoWidth,T.videoHeight,R,le,D);return}const $=T!==e&&D.overflow!=="visible"&&T!==document.body&&T!==document.documentElement;$&&(o.save(),o.beginPath(),o.roundRect(R.x,R.y,R.w,R.h,le),o.clip()),Me(),$&&o.restore()};oe(e,1);for(let T=0;T<B.length;T++){if(d){const D=B[T].element.getBoundingClientRect();if(!(D.right>d.left&&D.left<d.right&&D.bottom>d.top&&D.top<d.bottom))continue}oe(B[T].element,B[T].opacity,!0)}o.globalAlpha=1}function Ca(o,e,c,u,h){pa(o,e,{...h,origin:c,region:{left:c.left-u,top:c.top-u,right:c.left+c.width+u,bottom:c.top+c.height+u}})}function gt(o,e,{omega:c,zeta:u},h){const d=o.x-e;if(u>.9995){const C=o.v+c*d,M=Math.exp(-c*h);o.x=e+(d+C*h)*M,o.v=(o.v-c*C*h)*M}else{const C=c*Math.sqrt(1-u*u),M=(o.v+u*c*d)/C,p=Math.exp(-u*c*h),m=Math.cos(C*h),B=Math.sin(C*h),A=(d*m+M*B)*p;o.x=e+A,o.v=p*C*(M*m-d*B)-u*c*A}const v=Math.max(1,Math.abs(e)),y=Math.abs(o.x-e)<5e-4*v&&Math.abs(o.v)<.005*v;return y&&(o.x=e,o.v=0),!y}const Eo={amount:3.55,stack:3,select:.45,selectReach:1.6,selectSpread:1.2,selectLeave:.5,reach:1.65,spread:3,hold:.2,riseSpeed:60,fadeSpeed:5.5,spreadSpeed:5,cover:.9,coverUntil:.1,coverFadeSpeed:10,halo:.35},ee={line:1,band:.7,depth:.58,fall:1,soft:1,gain:1.8,dim:.65,under:.08,underFull:.24,reach:.55,reachMin:24,reachMax:96,near:.25,mid:.35,far:.4,bounce:.6,tint:1},Yo={...Eo,reach:.7,spread:.7,riseSpeed:24,coverUntil:.5};({...Eo});({...Yo});const yt={strength:.3,strengthDark:.16,press:1,size:.9,sizeMin:36,sizeMax:180,rise:.24,riseBounce:.2,fade:.42},Mt={press:{omega:16,zeta:.6},hoverX:{omega:17,zeta:.42},hoverY:{omega:12,zeta:.34},dropletOut:{omega:5,zeta:.72},dropletIn:{omega:13,zeta:.7},budBody:{omega:9,zeta:.6},budOut:{omega:10.8,zeta:.75},budIn:{omega:31.46,zeta:1}},be={smallUntil:72,smallReach:4,smallReachPerPx:.15,reach:3,reachPerPx:.04,reachMax:10,resistance:.55,follow:.18,followPerPx:5e-4,release:.5,releaseBounce:.42,stretch:.5,stretchPerSpeed:7e-5,stretchPerDrift:5e-5,smallStretchMax:.2,stretchMax:.12,driftIn:12,driftOut:10},Xt={on:!0,reach:1.2,reachMin:2,reachMax:6,light:.07,lightFade:1};function ma(o){return Math.min(Math.max(Xt.reach*o,Xt.reachMin),Math.max(Xt.reachMin,Xt.reachMax))}const St={wait:.117,lead:.05,stagger:.02,from:.5,seed:.35,grown:.55,grownStep:.05,overshoot:.06,softness:.26},Xo=new WeakSet;let La="default";const na=new Set;function Aa(o){return na.add(o),()=>{na.delete(o)}}const Fa=o=>o??La,Na=`[data-glass-tempo=quick]{--glass-swap-time:.25s;--glass-swap-ease:cubic-bezier(0.23,1,0.32,1);--glass-letter-time:.25s;--glass-letter-ease:cubic-bezier(0.23,1,0.32,1)}
[data-glass-tempo=default]{--glass-swap-time:.38s;--glass-swap-ease:cubic-bezier(.2,.8,.2,1);--glass-letter-time:.4s;--glass-letter-ease:ease-out}`;function ra(o,e,c=.55){return e>0?Math.sign(o)*e*(1-1/(Math.abs(o)*c/e+1)):0}const je=(o,e,c)=>o+(e-o)*c,O=(o,e=0,c=1)=>Math.max(e,Math.min(c,o)),kt=(o,e,c)=>{const u=O((c-o)/(e-o));return u*u*(3-2*u)},co=(o,e,c)=>[je(o[0],e[0],c),je(o[1],e[1],c),je(o[2],e[2],c)],Pa=o=>`rgb(${Math.round(o[0]*255)} ${Math.round(o[1]*255)} ${Math.round(o[2]*255)})`,za=o=>!!o&&o!=="transparent"&&!/rgba\(.*,\s*0\)$/.test(o)&&!/\/\s*0\)$/.test(o);function Da(o){for(let e=o;e;e=e.parentElement){const c=getComputedStyle(e).backgroundColor;if(za(c))return c}return getComputedStyle(document.documentElement).colorScheme.includes("dark")?"black":"white"}const So=120,ia=["uDrops[0]","uDrops[1]","uDrops[2]","uDrops[3]"],Oa=`#version 300 es
in vec2 a;
void main() { gl_Position = vec4(a, 0.0, 1.0); }
`,Ia=`#version 300 es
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
`;function Ua(){const o=document.createElement("canvas"),e=o.getContext("webgl2",{alpha:!0,premultipliedAlpha:!0,antialias:!1});if(!e)return null;const c=(t,a)=>{const i=e.createShader(t);return i?(e.shaderSource(i,a),e.compileShader(i),i):null},u=c(e.VERTEX_SHADER,Oa),h=c(e.FRAGMENT_SHADER,Ia),d=e.createProgram();if(!u||!h||!d)return null;if(e.attachShader(d,u),e.attachShader(d,h),e.linkProgram(d),!e.getProgramParameter(d,e.LINK_STATUS)){for(const t of[u,h])e.getShaderParameter(t,e.COMPILE_STATUS)||console.warn("[liquid-glass] shader failed to compile",e.getShaderInfoLog(t));return null}e.useProgram(d),e.bindBuffer(e.ARRAY_BUFFER,e.createBuffer()),e.bufferData(e.ARRAY_BUFFER,new Float32Array([-1,-1,3,-1,-1,3]),e.STATIC_DRAW);const v=e.getAttribLocation(d,"a");e.enableVertexAttribArray(v),e.vertexAttribPointer(v,2,e.FLOAT,!1,0,0);const y=()=>{const t=document.createElement("canvas");return{canvas:t,ctx:t.getContext("2d")}},C=t=>{e.texParameteri(e.TEXTURE_2D,e.TEXTURE_WRAP_S,e.CLAMP_TO_EDGE),e.texParameteri(e.TEXTURE_2D,e.TEXTURE_WRAP_T,e.CLAMP_TO_EDGE),e.texParameteri(e.TEXTURE_2D,e.TEXTURE_MAG_FILTER,e.LINEAR),e.texParameteri(e.TEXTURE_2D,e.TEXTURE_MIN_FILTER,t?e.LINEAR_MIPMAP_LINEAR:e.LINEAR)},M=t=>{const a=e.createTexture();return e.bindTexture(e.TEXTURE_2D,a),e.texImage2D(e.TEXTURE_2D,0,e.RGBA,1,1,0,e.RGBA,e.UNSIGNED_BYTE,new Uint8Array(4)),C(t),t&&e.generateMipmap(e.TEXTURE_2D),a},p=y(),m=(t,a,i,n)=>{const s=a.width,r=a.height;if(!t.tex||t.w!==s||t.h!==r?(t.tex&&e.deleteTexture(t.tex),t.tex=e.createTexture(),e.bindTexture(e.TEXTURE_2D,t.tex),C(i),e.texStorage2D(e.TEXTURE_2D,i?Math.floor(Math.log2(Math.max(s,r)))+1:1,e.RGBA8,s,r),t.w=s,t.h=r,n=null):e.bindTexture(e.TEXTURE_2D,t.tex),n&&p.ctx){const l=Math.min(s,Math.max(p.canvas.width,n.w)),f=Math.min(r,Math.max(p.canvas.height,n.h));(p.canvas.width!==l||p.canvas.height!==f)&&(p.canvas.width=l,p.canvas.height=f),n={x:Math.min(n.x,s-l),y:Math.min(n.y,r-f),w:l,h:f};const b=p.ctx;b.globalCompositeOperation="copy",b.imageSmoothingEnabled=!1,b.drawImage(a,n.x,n.y,n.w,n.h,0,0,n.w,n.h),e.texSubImage2D(e.TEXTURE_2D,0,n.x,r-n.y-n.h,e.RGBA,e.UNSIGNED_BYTE,p.canvas)}else n=null,e.texSubImage2D(e.TEXTURE_2D,0,0,0,e.RGBA,e.UNSIGNED_BYTE,a);return i&&e.generateMipmap(e.TEXTURE_2D),n??null},B=y(),A=y();if(!B.ctx||!A.ctx)return null;const z=12,I=new Map;let oe=0;const re=(t,a)=>{const i=y();return i.canvas.width=t,i.canvas.height=a,i},T=(t,a,i,n)=>{const s=`${t}x${a}|${i}x${n}`;let r=I.get(s);if(!r){if(I.size>=z){let l="",f=1/0;for(const[w,k]of I)k.used<f&&([l,f]=[w,k.used]);const b=I.get(l);for(const w of b?[b.back,b.front]:[])w&&(w.canvas.width=w.canvas.height=0);I.delete(l)}I.set(s,r={back:re(t,a),front:null,used:0})}return i&&!r.front&&(r.front=re(i,n)),r.used=++oe,r},D={most:2},ke=(t,a)=>{const i=t.refraction;if(!i||t.blob?.material||O(i.blurMix??1)<1)return 0;const n=Math.max(0,i.blur??0)*Math.min(1,Math.max(.05,t.tune?.frostEdge??1))*a;return n>0?O(Math.floor(Math.log2(n*.8)-.5),0,D.most):0},R=new Map,V=y();if(!V.ctx)return null;const Me=[],le=new Map,he=.5,ot=400,Ne=2e3;let $=!1,S=!1;const K={back:M(!0),front:M(!1)};e.activeTexture(e.TEXTURE3),e.bindTexture(e.TEXTURE_2D,K.front),e.activeTexture(e.TEXTURE0);const J=120;e.pixelStorei(e.UNPACK_FLIP_Y_WEBGL,!0),e.pixelStorei(e.UNPACK_PREMULTIPLY_ALPHA_WEBGL,!0),e.uniform1i(e.getUniformLocation(d,"uBack"),0),e.uniform1i(e.getUniformLocation(d,"uFront"),1),e.uniform1i(e.getUniformLocation(d,"uAround"),2);const Le={area:15e4,sigma:5,texel:2.5,most:3};e.uniform1i(e.getUniformLocation(d,"uFrostPic"),3);const H=e.getUniformLocation(d,"uFrostPass");let _=0;const ae={tex:null,fbo:null,w:0,h:0,broken:!1},Lt=(t,a)=>{if(ae.broken)return!1;if(ae.tex&&ae.w>=t&&ae.h>=a)return!0;const i=Math.max(ae.w,t),n=Math.max(ae.h,a);return ae.tex&&e.deleteTexture(ae.tex),ae.tex=e.createTexture(),e.activeTexture(e.TEXTURE3),e.bindTexture(e.TEXTURE_2D,ae.tex),C(!1),e.texStorage2D(e.TEXTURE_2D,1,e.RGBA8,i,n),ae.fbo??=e.createFramebuffer(),e.bindFramebuffer(e.FRAMEBUFFER,ae.fbo),e.framebufferTexture2D(e.FRAMEBUFFER,e.COLOR_ATTACHMENT0,e.TEXTURE_2D,ae.tex,0),ae.broken=e.checkFramebufferStatus(e.FRAMEBUFFER)!==e.FRAMEBUFFER_COMPLETE,e.bindFramebuffer(e.FRAMEBUFFER,null),ae.w=i,ae.h=n,!ae.broken},$t=new Map,Et=t=>($t.has(t)||$t.set(t,e.getUniformLocation(d,t)),$t.get(t)??null),$e=[],_e=[],At=[],x=(t,a,i,n,s)=>{_e.push(t),At.push(i===void 0?1:n===void 0?2:s===void 0?3:4),$e.push(a,i??0,n??0,s??0)},Qt=new Map,at=()=>{for(let t=0;t<_e.length;t++){const a=t*4,i=$e[a],n=$e[a+1],s=$e[a+2],r=$e[a+3],l=Qt.get(_e[t]);if(l&&l[0]===i&&l[1]===n&&l[2]===s&&l[3]===r)continue;l?[l[0],l[1],l[2],l[3]]=[i,n,s,r]:Qt.set(_e[t],[i,n,s,r]);const f=Et(_e[t]);At[t]===1?e.uniform1f(f,i):At[t]===2?e.uniform2f(f,i,n):At[t]===3?e.uniform3f(f,i,n,s):e.uniform4f(f,i,n,s,r)}},uo=new WeakMap,qe=new Set,Ft=window.matchMedia("(prefers-reduced-motion: reduce)");let ut=!1;const Nt=document.createElement("canvas");Nt.width=Nt.height=1;const g=Nt.getContext("2d",{willReadFrequently:!0}),_t=/^(?:#[0-9a-f]{3,8}|(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color)\([^()]*\)|black|white|transparent)$/i,Ve=new Map,xt=t=>{if(!g)return[1,1,1,1];const a=_t.test(t)&&!/currentcolor/i.test(t),i=a?Ve.get(t):void 0;if(i)return[i[0],i[1],i[2],i[3]];const n=document.createElement("span");n.style.color=t,document.body.appendChild(n);const s=getComputedStyle(n).color;n.remove(),g.clearRect(0,0,1,1),g.fillStyle=s,g.fillRect(0,0,1,1);const[r,l,f,b]=g.getImageData(0,0,1,1).data;return a&&(Ve.size>400&&Ve.clear(),Ve.set(t,[r/255,l/255,f/255,b/255])),[r/255,l/255,f/255,b/255]},ge={x:0,y:0,active:!1,moved:!1,mix:0},se={x:0,y:0,over:null,id:-1},ie=new Map;let Gt=!1;const Ke=t=>t.canvas.parentElement,Zt=t=>!!t.blob&&Math.abs(se.x-(t.sx-t.bodyX+t.blob.x))<=t.blob.hx&&Math.abs(se.y-(t.sy+t.blob.y))<=t.blob.hy,eo=(t,a)=>{if((Math.abs(se.x-a.sx)>a.hx||Math.abs(se.y-a.sy)>a.hy)&&!Zt(a))return!1;if(a.free)return!0;const i=Ke(t);return!!i&&se.over instanceof Node&&i.contains(se.over)&&!i.matches(':disabled, [data-disabled], [aria-disabled="true"]')},fo=t=>{const a=Ke(t);for(const[i,n]of ie){const s=Ke(i);if(i!==t&&!n.free&&i.visible&&a&&s&&s!==a&&a.contains(s)&&eo(i,n))return!1}return!0},Ht=(t,a,i)=>{const n=ie.get(t);if(!n)return!1;const s=n.press||n.key,r=s?yt.press:0;if(i){const l=n.glow.x!==r;return n.glow.x=r,n.glow.v=0,l}return gt(n.glow,r,s?{omega:2*Math.PI/Math.max(yt.rise,.01),zeta:O(1-yt.riseBounce,.05,1)}:{omega:2*Math.PI/Math.max(yt.fade,.01),zeta:1},a)},Pt=":is([role=option],[role=menuitem],[data-glass-item],[data-glass-pick])",Je=new Map,Tt=t=>{if(t<=0)return Eo;if(t>=1)return Yo;const a={...Eo};for(const i of Object.keys(a))a[i]=je(Eo[i],Yo[i],t);return a},zt=(t,a,i,n,s,r=!1)=>{const l=Ke(t);if(!l)return null;let f=Je.get(t);f||Je.set(t,f={glow:{x:0,v:0},spread:{x:0,v:0},x:0,y:0,hold:0,level:0,small:0,height:0,by:-1,key:!1,choice:!1,halo:!1});const b=l.getBoundingClientRect();f.glow.x<.08&&(f.spread.x=f.spread.v=0),f.x=a===void 0?0:O(a-(b.left+b.width/2),-b.width/2,b.width/2),f.y=i===void 0?0:O(i-(b.top+b.height/2),-b.height/2,b.height/2),f.choice=!!n,f.halo=r,f.height=(n??s??l).offsetHeight,f.small=n?0:1-kt(2,2.4,(s??l).offsetWidth/Math.max(f.height,1));const w=Tt(f.small);return f.level=Math.min(Math.max(f.glow.x,0)+(n?w.select:1),w.stack),f.hold=w.hold,G(),f},dt=(t,a,i)=>{const n=Je.get(t);if(!n)return!1;if(i){const w=n.glow.x!==0;return n.glow.x=n.glow.v=n.spread.x=n.spread.v=n.hold=0,w}const s=n.by!==-1||n.key||n.hold>0,r=n.hold>0;n.hold=Math.max(0,n.hold-a);const l=Tt(n.small),f=gt(n.glow,s?n.level:0,{omega:s?l.riseSpeed:l.fadeSpeed,zeta:1},a),b=gt(n.spread,s||n.glow.x>.004?1:0,{omega:l.spreadSpeed,zeta:1},a);return r||f||b&&n.glow.x>.004},wt=t=>{const a=Je.get(t);if(!a||a.glow.x<=.004)return;const i=Tt(a.small),n=Math.max(.5,t.grow??1),s=O(a.spread.x),r=a.choice?i.selectReach+i.selectSpread*s:i.reach+i.spread*s;return{x:a.x/n,y:a.y/n,r:a.height*r,amount:Math.max(0,a.glow.x)*i.amount,blob:1,halo:a.halo?{around:"body",amount:i.halo}:void 0}},it=new Map,po=t=>{let a=it.get(t);return a||it.set(t,a={x:{x:0,v:0},y:{x:0,v:0},by:null,driftX:0,driftY:0,own:null,moved:"",scaled:""}),a},mo=(t,a)=>{const i=t.getBoundingClientRect();return{x:i.left+i.width/2-a.x.x,y:i.top+i.height/2-a.y.x}},go=(t,a)=>{a.by=null,t.held=!1},xo=(t,a,i)=>{const n=it.get(t);if(!n&&t.grow===void 0)return!1;const s=Ke(t);if(!s)return!1;const r=n??po(t);r.by&&t.pull!==!0&&go(t,r);let l=1,f=1,b=!1;if(i)r.x.x=r.x.v=r.y.x=r.y.v=r.driftX=r.driftY=0;else if(r.by||r.x.x!==0||r.y.x!==0||r.x.v!==0||r.y.v!==0||r.driftX!==0||r.driftY!==0){const Te=Math.max(s.offsetWidth,1),Re=Math.max(s.offsetHeight,1),Ue=Math.max(Te,Re),U=Ue<=be.smallUntil;let de=0,ce=0;const W=r.by;if(W){const j=mo(s,r),ve=U?W.nowX-W.x-(j.x-W.cx):W.nowX-O(W.nowX,j.x-Te/2,j.x+Te/2),q=U?W.nowY-W.y-(j.y-W.cy):W.nowY-O(W.nowY,j.y-Re/2,j.y+Re/2),Q=U?be.smallReach+be.smallReachPerPx*Ue:Math.min(be.reachMax,be.reach+be.reachPerPx*Ue);de=ra(ve,Q,be.resistance),ce=ra(q,Q,be.resistance),a>0&&(r.driftX+=((j.x-W.lastX)/a-r.driftX)*Math.min(1,a*be.driftIn),r.driftY+=((j.y-W.lastY)/a-r.driftY)*Math.min(1,a*be.driftIn)),W.lastX=j.x,W.lastY=j.y}else r.driftX=Math.abs(r.driftX)<1?0:r.driftX*Math.exp(-a*be.driftOut),r.driftY=Math.abs(r.driftY)<1?0:r.driftY*Math.exp(-a*be.driftOut);const me=W?{omega:2*Math.PI/(be.follow+be.followPerPx*W.size),zeta:1}:{omega:2*Math.PI/be.release,zeta:1-be.releaseBounce},Oe=gt(r.x,de,me,a),Ae=gt(r.y,ce,me,a),X=U?be.smallStretchMax:be.stretchMax,et=(j,ve,q)=>Math.min(X,be.stretch*Math.abs(j.x)/ve+be.stretchPerSpeed*Math.abs(j.v)+be.stretchPerDrift*Math.abs(q)),Be=et(r.x,Te,r.driftX),ne=et(r.y,Re,r.driftY);l=(1+Be)/Math.sqrt(1+ne),f=(1+ne)/Math.sqrt(1+Be),b=!!W||Oe||Ae||r.driftX!==0||r.driftY!==0}const w=Math.abs(r.x.x)>.01||Math.abs(r.y.x)>.01,k=`${r.x.x.toFixed(3)}px`,N=`${r.y.x.toFixed(3)}px`,L=w?r.own?`calc(${r.own[0]} + ${k}) calc(${r.own[1]??"0px"} + ${N})`:`${k} ${N}`:"",P=t.grow??1,te=Math.abs(l-1)<1e-4&&Math.abs(f-1)<1e-4,F=te?P===1?"":P.toFixed(4):`${(P*l).toFixed(5)} ${(P*f).toFixed(5)}`;(L!==r.moved||F!==r.scaled)&&(b=!0),L!==r.moved&&(s.style.translate=r.moved=L),F!==r.scaled&&(s.style.scale=r.scaled=F);const ue=t.pulled??(t.pulled={x:0,y:0,sx:1,sy:1});return ue.x=w?r.x.x:0,ue.y=w?r.y.x:0,ue.sx=te?1:l,ue.sy=te?1:f,b},xe=t=>{const a=ge.x-t.screenX,i=ge.y-t.screenY,n=Math.hypot(a,i),s=t.cursorLight?ge.mix:0;return{aim:s>0&&n>.5?Math.round(Math.atan2(i,a)*(360/Math.PI))*Math.PI/360:-Math.PI/2,mix:s}},wo=(t,a)=>{const i=a.pointerLight!==!1?O(t.glow.x):0;if(i<=0)return null;const n=.2126*a.surface[0]+.7152*a.surface[1]+.0722*a.surface[2],s=t.onBlob&&t.blob?Math.max(t.blob.hx,t.blob.hy):Math.max(a.hx,a.hy),r=O(yt.size*2*s,yt.sizeMin,Math.max(yt.sizeMin,yt.sizeMax));return[t.x,t.y,r,i*O(je(yt.strengthDark,yt.strength,kt(.25,.6,n)))]},We=4,Ro=Array.from({length:We},(t,a)=>["uNear","uNearShape","uNearTint","uNearLine","uNearLook","uNearShade","uNearMirror","uNearGlow","uNearLight"].map(i=>`${i}[${a}]`)),Bo=Array.from({length:We},(t,a)=>`uNearPair[${a}]`),ft=Ro[0].length*4+2,to=t=>t.refraction?t.strength*Math.max(0,t.tune?.mirror??1)*O((1-t.refraction.frost)/.4):0,Co=t=>{const a=t.reflection?O(t.reflection.height*ee.reach,ee.reachMin,Math.max(ee.reachMin,ee.reachMax)):0;return{deep:Math.max(.01,ee.depth)*Math.max(1,Math.min(t.hx,t.hy,a||1/0)),reach:to(t)>0&&t.reflection?a:0,soft:Math.max(0,ee.soft)*a}},Ee=new Map;let oo=new Set,Yt=!1;const Lo=(t,a)=>{const i=Ke(t);if(!i||!a||a.width<2||a.height<2)return null;const n=a.scale&&a.scale>0?a.scale:1,s=Math.max(0,Math.min(a.radius,a.hx-.5,a.hy-.5)),r=a.refraction?(a.band??0)*a.unit:0;return{v:t,m:a,host:i,g:n,sx:a.screenX,sy:a.screenY,x:a.screenX+a.bodyX*n,y:a.screenY,hx:Math.max(a.hx,.5*a.unit)*n,hy:Math.max(a.hy,.5*a.unit)*n,r:s*n,fr:Math.min(Math.max(s,r),Math.max(0,Math.min(a.hx,a.hy)-.5))*n,rest:So*a.unit*n,du:a.unit*n}},Ao=(t,a,i,n,s)=>{const r=1/t.du,l=a.m,f=l.refraction,b=l.border?Math.max(0,l.borderWidth??1):0,w=l.border??l.color;s.push((a.x-t.sx)*r,(a.y-t.sy)*r,a.hx*r,a.hy*r),s.push(a.r*r,a.fr*r,Math.max(i*r,.001),Math.max(l.bevel,2)*a.du*r),s.push(l.color[0],l.color[1],l.color[2],f?O(f.frost):0),s.push(w[0],w[1],w[2],b>0?O(l.borderAlpha??1):0),s.push((f?.refract??0)*a.du*r,f?1:0,b*a.g*r,xe(l).aim),s.push(l.shadow*l.strength,l.shadowSoftness*a.du*r,l.shadowOffset*a.du*r,a.du*r);const k=Co(l),N=to(t.m);s.push(k.deep*a.g*r,k.reach*a.g*r,k.soft*a.g*r,N>0?to(l)/N:0);const L=l.glow??wt(a.v);L?s.push((a.sx+L.x*a.g-t.sx)*r,(a.sy+L.y*a.g-t.sy)*r,L.r*a.g*r,Math.max(0,L.amount)):s.push(0,0,1,0);const P=ie.get(a.v),te=P?wo(P,l):null;te?s.push((a.sx+te[0]*a.g-t.sx)*r,(a.sy+te[1]*a.g-t.sy)*r,te[2]*a.g*r,te[3]):s.push(0,0,1,0),s.push(t.host.compareDocumentPosition(a.host)&Node.DOCUMENT_POSITION_FOLLOWING?1:0,n)},Y=t=>{const a=[],i=new Set;for(const l of qe){if(l.button!==!0||!l.visible)continue;i.add(l);let f=t.get(l);f===void 0&&t.set(l,f=l.lens(!1));const b=Lo(l,f);b&&a.push(b)}oo=i;const n=new Set,s=new Set,r=new Set;for(const l of a){const f=[];for(const L of a){if(L===l||l.host.contains(L.host)||L.host.contains(l.host))continue;const P=ma(Math.min(l.rest,L.rest));if(P<=0)continue;const te=Math.max(Math.abs(L.x-l.x)-l.hx-L.hx,Math.abs(L.y-l.y)-l.hy-L.hy),F=P*(1-kt(.5,1,te/P));F>.05&&f.push({b:L,gap:te,k:F,join:(1-kt(P/4,P/2,te))*O(Xt.light)})}f.sort((L,P)=>L.gap-P.gap);const b=[],w=[];for(const{b:L,k:P,join:te}of f.slice(0,We))Ao(l,L,P,te,b),w.push(L.host);const k=Ee.get(l.v);((k?.length??0)!==b.length||b.some((L,P)=>L!==k[P]))&&n.add(l.v),b.length?(Ee.set(l.v,b),r.add(l.v)):Ee.delete(l.v);const N=l.v.near??[];(N.length!==w.length||w.some(L=>!N.includes(L)))&&(l.v.near=w.length?w:void 0,s.add(l.v))}for(const l of[...Ee.keys()])r.has(l)||(Ee.delete(l),n.add(l));return{changed:n,regrouped:s}},Ge={grain:32,most:.85},Pe=(t,a,i,n,s,r)=>{const l=a.refraction;if(!l?.part||r||(l.blur??0)>0||(l.radial??0)>0||l.bezel&&l.bezel.depth>0||l.magnify<=-1||a.blob||a.droplet&&a.droplet.r>0||a.droplets?.length||t.button===!0&&Xt.on&&Ee.get(t)?.length)return null;const f=a.unit,b=l.magnify>=0?1:1/(1+l.magnify),w=Math.max(a.hx,f/2)+2,k=Math.max(a.hy,f/2)+2,N=Math.abs(l.refract)*(1+.35*Math.abs(l.dispersion))*f,L=Math.max(l.blurCenter,l.blurEdge)+Math.log2(Math.max(f*i/2.27,.001)),P=2**(Math.ceil(Math.max(L,0))+2)+4,te=(Ue,U,de)=>{const ce=Math.max(0,Math.floor(O(Ue*i,0,de)-P)),W=Math.min(de,Math.ceil(O(U*i,0,de)+P)),me=Math.min(de,Math.ceil((W-ce)/Ge.grain)*Ge.grain);return[Math.max(0,Math.min(ce,de-me)),me]},[F,ue]=te(a.cx+Math.min(0,b*(a.bodyX-w))-N,a.cx+Math.max(0,b*(a.bodyX+w))+N,n),[Te,Re]=te(a.cy-b*k-N,a.cy+b*k+N,s);return ue*Re<Ge.most*n*s?{x:F,y:Te,w:ue,h:Re}:null},ze=(t,a)=>!t||!!a&&t.x<=a.x&&t.y<=a.y&&t.x+t.w>=a.x+a.w&&t.y+t.h>=a.y+a.h,De={pad:3,most:.85},Qe=(t,a,i,n,s,r)=>{if(s||r||t.blob||t.droplet&&t.droplet.r>0||t.droplets?.length)return null;const l=t.unit,f=Math.max(t.hx/l,.5),b=Math.max(t.hy/l,.5);let w=f,k=b,N=b;if(t.shadow*t.strength>0){const Ue=t.shadowSoftness,U=t.shadowOffset;if(!(Ue>0)||!Number.isFinite(U))return null;w=f+1.5*Ue,k=b+Math.max(0,Ue-U,1.5*Ue-1.6*U),N=b+Math.max(0,Ue+U,1.5*Ue+1.6*U)}const L=l*a,P=(t.cx+t.bodyX)/l,te=t.cy/l,F=Math.max(0,Math.floor((P-w)*L)-De.pad),ue=Math.min(i,Math.ceil((P+w)*L)+De.pad),Te=Math.max(0,Math.floor((te-k)*L)-De.pad),Re=Math.min(n,Math.ceil((te+N)*L)+De.pad);return ue>F&&Re>Te&&(ue-F)*(Re-Te)<De.most*i*n?{x:F,y:Te,w:ue-F,h:Re-Te}:null},lt=(t,a,i,n)=>{const s=n!==void 0?n:t.lens(a);let r=uo.get(t);if(r||uo.set(t,r={sent:[],box:""}),!s||s.width<2||s.height<2){t.ctx.clearRect(0,0,t.canvas.width,t.canvas.height),r.sent.length=0;return}const l=`${s.left}|${s.top}|${s.width}|${s.height}`;if(l!==r.box){r.box=l;const E=t.canvas.style;E.left=`${s.left}px`,E.top=`${s.top}px`,E.width=`${s.width}px`,E.height=`${s.height}px`}const f=Math.min(window.devicePixelRatio||1,2),b=Math.max(2,Math.round(s.width*f)),w=Math.max(2,Math.round(s.height*f));(t.canvas.width!==b||t.canvas.height!==w)&&(t.canvas.width=b,t.canvas.height=w,r.sent.length=0);const k=s.unit,N=s.refraction;let L=!0,P,te;const F=!!N&&N.paint.length>1,ue=ke(s,f),Te=N?.part?Pe(t,s,f,b,w,ue):null;if(N){P=R.get(t),P||R.set(t,P={back:{tex:null,w:0,h:0},front:{tex:null,w:0,h:0},w:0,h:0,skip:0,at:0,held:null});const E=performance.now(),we=P.w===b&&P.h===w&&P.skip===ue,pe=ze(P.held,Te);if(L=!i&&we&&pe&&E-P.at<J,!L){const rt=ue?Math.max(2,Math.ceil(b/2**ue)):b,Bt=ue?Math.max(2,Math.ceil(w/2**ue)):w,Ye=T(rt,Bt,F?b:0,F?w:0);Ye.back.ctx.setTransform(1,0,0,1,0,0),Ye.back.ctx.clearRect(0,0,rt,Bt),ue?Ye.back.ctx.setTransform(rt/s.width,0,0,Bt/s.height,0,0):Ye.back.ctx.setTransform(f,0,0,f,0,0),F&&Ye.front&&(Ye.front.ctx.setTransform(1,0,0,1,0,0),Ye.front.ctx.clearRect(0,0,b,w),Ye.front.ctx.setTransform(f,0,0,f,0,0)),L=N.paint(Ye.back.ctx,(Ye.front??A).ctx)===!1&&we&&pe,L||(te=Ye,P.w=b,P.h=w,P.skip=ue,P.at=E)}}$e.length=_e.length=At.length=0;const Re=N?O((1-N.frost)/.4):0,Ue=s.strength*Math.max(0,s.tune?.mirror??1)*Re,U=Ue>.001?s.reflection:void 0;if(a&&s.reflection&&!U){const E=le.get(t);E&&(E.due=!0)}let de;if(U){let E=le.get(t);E||le.set(t,E={pic:{tex:null,w:0,h:0},w:0,h:0,at:0,left:0,top:0,reach:0,due:!0,timer:0,busy:!1});const we=E,pe=O(U.height*ee.reach,ee.reachMin,Math.max(ee.reachMin,ee.reachMax)),rt=Math.max(2,Math.ceil((s.width+2*pe)*he)),Bt=Math.max(2,Math.ceil((s.height+2*pe)*he)),Ye=performance.now();if((a||U.live&&i||E.w!==rt||E.h!==Bt||E.reach!==pe)&&(E.due=!0),E.due&&E.w&&$&&!U.live&&Ye-E.at<Ne)E.busy=!0;else if(E.due&&E.w&&Ye-E.at<ot)E.timer||(E.timer=window.setTimeout(()=>{we.timer=0,le.get(t)===we&&(t.repaint=!0,G())},ot-(Ye-E.at)));else if(E.due){E.due=!1,(V.canvas.width!==rt||V.canvas.height!==Bt)&&(V.canvas.width=rt,V.canvas.height=Bt);const No=V.ctx;No.setTransform(1,0,0,1,0,0),No.clearRect(0,0,rt,Bt),No.setTransform(he,0,0,he,pe*he,pe*he),U.paint(No,pe),de=E,E.w=rt,E.h=Bt,E.at=Ye,E.left=s.left,E.top=s.top,E.reach=pe,Me.push(E),L=!1}x("uAroundBox",(E.left-s.left-E.reach)/k,(E.top-s.top-E.reach)/k,E.w/he/k,E.h/he/k),x("uAroundScale",he*k),x("uReach",pe/k)}else x("uAroundBox",0,0,1,1),x("uAroundScale",1),x("uReach",0);x("uTextured",N?1:0),x("uRefract",N?.refract??0),x("uMag",N?.magnify??0),x("uDisp",N?.dispersion??0),x("uBlurCenter",N?.blurCenter??0),x("uBlurEdge",N?.blurEdge??0),x("uBlurShift",Math.log2(Math.max(k*f/2.27,.001))),x("uFrost",N?.frost??0),x("uBackSkip",ue),x("uFrostBlur",Math.max(0,N?.blur??0)/k),x("uFrostMix",O(N?.blurMix??1));const ce=Math.max(0,N?.radial??0);x("uRadial",ce*window.innerWidth/k,ce*window.innerHeight/k);const W=N?.bezel&&N.bezel.depth>0?N.bezel:void 0;x("uBezel",W?W.depth/k:0,W?W.bend/k:0,W?O(W.zoom??1,.25,8):1,W?Math.max(0,W.split??0):0),x("uBezelShine",W?O(W.shine??0):0),x("uCssPx",1/k),x("uSize",b,w),x("uUnit",k*f),x("uDevicePx",1/(k*f)),x("uCenter",s.cx/k,s.cy/k),x("uHalf",Math.max(s.hx/k,.5),Math.max(s.hy/k,.5));const me=Math.max(0,Math.min(s.radius,s.hx-.5,s.hy-.5)/k);x("uRadius",me);const Oe=N?W?W.depth/k:s.band??0:0;x("uBand",Oe);const Ae=E=>Math.min(Math.max(E,Oe),Math.max(0,(Math.min(s.hx,s.hy)-.5)/k));x("uFieldRadius",Ae(me));const[X,et,Be,ne]=s.corners?s.corners.map(E=>Math.max(0,Math.min(E,s.hx-.5,s.hy-.5)/k)):[me,me,me,me];x("uCorners",X,et,Be,ne),x("uFieldCorners",Ae(X),Ae(et),Ae(Be),Ae(ne)),x("uBodyX",s.bodyX/k),x("uDrop",(s.droplet?.x??0)/k,(s.droplet?.r??0)/k,(s.droplet?.k??0)/k);const j=s.droplets,ve=j?Math.min(ia.length,j.length):0;x("uDropCount",ve);for(let E=0;E<ve;E++)x(ia[E],j[E].x/k,j[E].y/k,j[E].r/k,j[E].k/k);const q=s.blob;x("uBlob",(q?.x??0)/k,(q?.y??0)/k,(q?.hx??0)/k,(q?.hy??0)/k),x("uBlobShape",(q?.r??0)/k,(q?.k??0)/k),x("uBlobNeck",(q?.neck?.x??0)/k,(q?.neck?.w??0)/k),x("uBlobFade",q?.fade?.amount??0,q?.fade?.reach??.5);const Q=q?.material;x("uBlobMat",O(Q?.frost??0),Math.max(0,Q?.blur??0)/k,Math.max(.05,Q?.bendCurve??1.6),.35*Math.max(.05,Q?.bendDepth??1)),x("uBlobLine",Math.max(0,Q?.borderWidth??0)/k,O(Q?.borderAlpha??0),Q?1:0,O(Q?.borderShade??1));const Ie=Q?.color??s.color;x("uBlobLook",Ie[0],Ie[1],Ie[2],Math.max(0,Q?.saturation??s.tune?.saturation??1)),x("uBevel",Math.max(s.bevel,2));const Z=s.tune??{};x("uRim",.55*s.strength*(Z.rim??1)),x("uCaustic",.08*s.strength*(Z.caustic??1)),x("uInner",.1*s.strength*(Z.inner??1)),x("uTopRefl",.3*s.strength*(Z.reflection??1)),x("uTopBase",.02*s.strength*(Z.reflection??1)),x("uRimWidth",Math.max(.05,Z.rimWidth??1)),x("uFresnel",.02*(Z.fresnel??1));const ro=s.reflection?O(s.reflection.height*ee.reach,ee.reachMin,Math.max(ee.reachMin,ee.reachMax)):0,Kt=Math.max(.01,ee.depth)*Math.max(1,Math.min(s.hx,s.hy,ro||1/0))/k;x("uMirror",O(ee.line)*Ue,ee.band*Ue,Kt,O(ee.dim)),x("uSoft",Math.max(0,ee.soft)*ro/k);const Ot=Math.max(ee.near+ee.mid+ee.far,.001);x("uSeen",ee.near/Ot,ee.mid/Ot,ee.far/Ot,Math.max(0,ee.gain)),x("uBounce",Math.max(0,ee.bounce),O(ee.tint)*Re),x("uFall",Math.max(.05,ee.fall)),x("uUnder",Math.max(0,ee.under),Math.max(ee.under+.001,ee.underFull)),x("uBendCurve",Math.max(.05,Z.bendCurve??1.6)),x("uEdgeBand",.35*Math.max(.05,Z.bendDepth??1)),x("uSaturation",Math.max(0,Z.saturation??1)),x("uFrostEdge",Math.max(.05,Z.frostEdge??1)),x("uShadow",s.shadow*s.strength),x("uShadowSoft",s.shadowSoftness),x("uShadowOffset",s.shadowOffset),x("uShadowFlush",s.shadowFlush?1:0),x("uSurface",...s.surface),x("uColor",...s.color),x("uEdgeClear",s.edgeClear),x("uBorder",...s.border??s.color);const It=s.outline&&s.outline.alpha>0?Math.max(0,s.outline.width):0;x("uBorderWidth",s.border?(Math.max(0,s.borderWidth??1)+It)/k:0),x("uOutline",...s.outline?.color??s.color,It?O(s.outline.alpha):0),x("uOutlineWidth",It/k),x("uBorderAlpha",O(s.borderAlpha??1));const{aim:yo,mix:io}=xe(s);x("uLightDir",Math.cos(yo),Math.sin(yo)),x("uLightMix",io);const st=s.glow??wt(t);x("uGlow",(st?.x??0)/k,(st?.y??0)/k,(st?.r??0)/k,Math.max(0,st?.amount??0)),x("uGlowHalo",st?.halo?st.halo.around==="blob"&&q?2:1:0,O(st?.halo?.amount??0)),x("uGlowBlob",O(st?.blob??1));let fe=ie.get(t);const vt=s.lightOf&&s.lightOf!==t?ie.get(s.lightOf):void 0;if(vt)fe={...vt,x:vt.x+vt.sx-vt.bodyX-s.screenX,y:vt.y+vt.sy-s.screenY};else if(s.pointerLight!==!1){if(!fe){const we=Ke(t);fe={glow:{x:0,v:0},x:0,y:0,press:!1,key:!1,free:!!we&&getComputedStyle(we).pointerEvents==="none",sx:0,sy:0,hx:0,hy:0,bodyX:0,blob:null,onBlob:!1},ie.set(t,fe)}fe.sx=s.screenX+s.bodyX,fe.sy=s.screenY,fe.hx=s.hx,fe.hy=s.hy,fe.bodyX=s.bodyX,fe.blob=q?{x:q.x,y:q.y,hx:q.hx,hy:q.hy}:null;const E=fe.press||se.id!==-1&&eo(t,fe)&&fo(t);E!==fe.press&&(Gt=!0,E&&(fe.x=se.x-s.screenX,fe.y=se.y-s.screenY,fe.onBlob=Zt(fe)&&(Math.abs(se.x-fe.sx)>fe.hx||Math.abs(se.y-fe.sy)>fe.hy))),fe.press=E}const Ut=fe?wo(fe,s):null;Ut?x("uLight",Ut[0]/k,Ut[1]/k,Ut[2]/k,Ut[3]):x("uLight",0,0,1,0);const mt=t.button===!0&&Xt.on?Ee.get(t):void 0,Ce=mt?Math.min(We,mt.length/ft):0;x("uNearCount",Ce),Ce&&x("uNearFade",Math.max(.01,Xt.lightFade));for(let E=0;E<Ce;E++){const we=Ro[E];for(let pe=0;pe<we.length;pe++){const rt=E*ft+pe*4;x(we[pe],mt[rt],mt[rt+1],mt[rt+2],mt[rt+3])}x(Bo[E],mt[E*ft+ft-2],mt[E*ft+ft-1])}if(L&&r.sent.length===$e.length&&$e.every((E,we)=>E===r.sent[we]))return;r.sent=$e.slice(),(o.width<b||o.height<w)&&(o.width=Math.max(o.width,b),o.height=Math.max(o.height,w)),e.viewport(0,0,b,w),e.activeTexture(e.TEXTURE0),P&&te?P.held=m(P.back,te.back.canvas,!0,Te):e.bindTexture(e.TEXTURE_2D,P?.back.tex??K.back),e.activeTexture(e.TEXTURE1),P&&te?.front&&F?m(P.front,te.front.canvas,!1):e.bindTexture(e.TEXTURE_2D,F&&P?.front.tex||K.front),e.activeTexture(e.TEXTURE2),de?m(de.pic,V.canvas,!0):e.bindTexture(e.TEXTURE_2D,U&&le.get(t)?.pic.tex||K.back),at();const tt=N&&!q?.material?Math.max(0,N.blur??0)*Math.min(1,Math.max(.05,Z.frostEdge??1))*f:0,nt=tt>=Le.sigma&&4*s.hx*s.hy*f*f>=Le.area?Math.min(Le.most,Math.floor(tt/Le.texel)):0,Jt=nt>=2?Math.ceil(b/nt)+1:0,Fo=nt>=2?Math.ceil(w/nt)+1:0;if(nt>=2&&Lt(Jt,Fo)){const E=1/(nt*ae.w),we=1/(nt*ae.h);e.activeTexture(e.TEXTURE3),e.bindTexture(e.TEXTURE_2D,K.front),e.bindFramebuffer(e.FRAMEBUFFER,ae.fbo),e.invalidateFramebuffer(e.FRAMEBUFFER,[e.COLOR_ATTACHMENT0]),e.viewport(0,0,Jt,Fo),e.uniform4f(H,1,nt,E,we),e.drawArrays(e.TRIANGLES,0,3),e.bindFramebuffer(e.FRAMEBUFFER,null),e.viewport(0,0,b,w),e.bindTexture(e.TEXTURE_2D,ae.tex),e.uniform4f(H,2,nt,E,we),_=2}else _&&(e.uniform4f(H,0,1,0,0),_=0);const Fe=Qe(s,f,b,w,Ce,!!st?.halo);Fe&&(e.enable(e.SCISSOR_TEST),e.scissor(Fe.x,w-Fe.y-Fe.h,Fe.w,Fe.h)),e.drawArrays(e.TRIANGLES,0,3),t.ctx.clearRect(0,0,b,w),Fe?(e.disable(e.SCISSOR_TEST),t.ctx.drawImage(o,Fe.x,o.height-w+Fe.y,Fe.w,Fe.h,Fe.x,Fe.y,Fe.w,Fe.h)):t.ctx.drawImage(o,0,o.height-w,b,w,0,0,b,w),t.drawn?.()},pt=new Set,bt=t=>{let a=!1;for(const i of[...pt])i(t)?a=!0:pt.delete(i);return a};let Ze=!1,Rt=0;const ct=t=>{const a=Rt?Math.min((t-Rt)/1e3,.03333333333333333):.016666666666666666;Rt=t,Ze=bt(a),Ze?requestAnimationFrame(ct):Rt=0},jt=()=>{Ze||!pt.size||(Ze=!0,requestAnimationFrame(ct))};let He=0,Xe=0;const Dt=()=>document.documentElement.hasAttribute("data-youyu-resizing"),ht=t=>{if(He=0,ut||Dt()){Xe=0;return}const a=Xe?Math.min((t-Xe)/1e3,1/30):1/60;Xe=t;const i=Ft.matches,n=ge.active&&!i?1:0,s=ge.mix;ge.mix+=(n-ge.mix)*Math.min(1,a*6),Math.abs(ge.mix-n)<.002&&(ge.mix=n);const r=ge.moved||ge.mix!==s;ge.moved=!1;let l=ge.mix!==n;$=S||l,bt(a)&&(l=$=!0);const f=[];let b=Yt;Yt=!1;for(const w of qe){const k=w.step(a,i),N=xo(w,a,i),L=k||N,P=Ht(w,a,i),te=dt(w,a,i),F=P||te;(L||F)&&(l=$=!0);const ue=w.button===!0;if(ue&&w.visible!==oo.has(w)&&(b=!0),!w.visible)continue;const Te=w.repaint===!0;if(L||F||w.dirty||Te||r){const Re=w.dirty;w.dirty=!1,w.repaint=!1,ue?f.push({v:w,refresh:Re,repaint:L||Re||Te}):lt(w,Re,L||Re||Te)}}if(f.length||b){const w=new Map;for(const L of f)w.set(L.v,L.v.lens(L.refresh));const{changed:k,regrouped:N}=Y(w);for(const L of f)lt(L.v,L.refresh,L.repaint||N.has(L.v),w.get(L.v));for(const L of k)L.visible&&!f.some(P=>P.v===L)&&lt(L,!1,N.has(L),w.get(L))}if(Gt&&(l=!0),Gt=!1,l)for(const w of Me)w.busy=!0;if(Me.length=0,S=l,l)G();else{He||(Xe=0);let w=!1;for(const[k,N]of le)N.busy&&(N.busy=!1,N.due=!0,N.at=0,k.repaint=!0,w=!0);w&&G()}},G=()=>{!He&&!ut&&!Dt()&&(He=requestAnimationFrame(ht))},qt=()=>{for(const t of qe)t.dirty=!0;G()};window.addEventListener("pointermove",t=>{t.pointerType==="mouse"&&(ge.x=t.clientX,ge.y=t.clientY,ge.active=!0,ge.moved=!0,G())},{passive:!0}),document.documentElement.addEventListener("pointerleave",()=>{ge.active=!1,ge.moved=!0,G()}),window.addEventListener("pointerdown",t=>{if(t.button!==0||Ft.matches||!(t.target instanceof Node)||Xo.has(t))return;let a=null,i=null;for(const r of qe){const l=Ke(r);if(!(r.pull!==!0||!l||!l.contains(t.target)||l.matches(':disabled, [data-disabled], [aria-disabled="true"]'))){if(it.get(r)?.by)return;(!i||i.contains(l))&&(a=r,i=l)}}if(!a||!i)return;const n=po(a);if(!n.moved){const r=getComputedStyle(i).translate;n.own=!r||r==="none"?null:r.split(" ")}const s=mo(i,n);n.by={id:t.pointerId,x:t.clientX,y:t.clientY,nowX:t.clientX,nowY:t.clientY,cx:s.x,cy:s.y,lastX:s.x,lastY:s.y,size:Math.max(i.offsetWidth,i.offsetHeight)},n.driftX=n.driftY=0,a.held=!0,G()},{passive:!0,capture:!0}),window.addEventListener("pointermove",t=>{for(const a of it.values())a.by?.id===t.pointerId&&(a.by.nowX=t.clientX,a.by.nowY=t.clientY,G())},{passive:!0,capture:!0});const bo=t=>{for(const[a,i]of it)i.by?.id===t.pointerId&&(go(a,i),G())};window.addEventListener("pointerup",bo,{passive:!0,capture:!0}),window.addEventListener("pointercancel",bo,{passive:!0,capture:!0});const vo=()=>{ge.moved=!0,G()};window.addEventListener("pointermove",t=>{t.pointerId===se.id&&(se.x=t.clientX,se.y=t.clientY,se.over=t.target,vo())},{passive:!0,capture:!0}),window.addEventListener("pointerdown",t=>{t.button!==0||Xo.has(t)||(se.x=t.clientX,se.y=t.clientY,se.over=t.target,se.id=t.pointerId,vo())},{passive:!0,capture:!0});const ao=t=>{if(t.pointerId===se.id){se.id=-1;for(const a of ie.values())a.press=!1;vo()}};window.addEventListener("pointerup",ao,{passive:!0,capture:!0}),window.addEventListener("pointercancel",ao,{passive:!0,capture:!0}),window.addEventListener("pointerdown",t=>{if(t.button!==0||Xo.has(t)||!(t.target instanceof Node))return;const a=t.target instanceof Element?t.target.closest(Pt):null,i=a&&!a.matches('[data-disabled], [aria-disabled="true"]')?a:null;let n=null,s=null;for(const l of qe){const f=Ke(l);!f||f.matches(':disabled, [data-disabled], [aria-disabled="true"]')||(l.button===!0?!(l.pressArea??f).contains(t.target):!i||l.choices===!1||!l.visible||!f.contains(i))||(!s||s.contains(f))&&(n=l,s=f)}const r=n&&zt(n,t.clientX,t.clientY,n.button===!0?void 0:i??void 0);r&&(r.by=t.pointerId)},{passive:!0,capture:!0});const so=t=>{for(const a of Je.values())a.by===t.pointerId&&(a.by=-1,G())};window.addEventListener("pointerup",so,{passive:!0,capture:!0}),window.addEventListener("pointercancel",so,{passive:!0,capture:!0});const Vt=t=>{if(t.key!==" "&&t.key!=="Enter")return;const a=t.type==="keydown";if(a&&t.repeat)return;if(!a){for(const f of Je.values())f.key=!1;return G()}const i=document.activeElement;if(!i)return;const n=i.closest(Pt),s=n&&!n.matches('[data-disabled], [aria-disabled="true"]')?n:null;let r=null,l=null;for(const f of qe){const b=Ke(f);if(!(!b||b.matches(':disabled, [data-disabled], [aria-disabled="true"]')))if(f.button===!0){if(!i.contains(f.canvas))continue;const w=zt(f);w&&(w.key=!0)}else s&&f.choices!==!1&&f.visible&&b.contains(s)&&(!l||l.contains(b))&&(r=f,l=b)}if(r&&s){const f=s.getBoundingClientRect(),b=zt(r,f.left+f.width/2,f.top+f.height/2,s);b&&(b.key=!0)}G()};window.addEventListener("keydown",Vt,!0),window.addEventListener("keyup",Vt,!0),window.addEventListener("focusout",()=>{for(const t of Je.values())t.key=!1;G()},!0);const no=t=>{if(t.key!==" "&&t.key!=="Enter")return;const a=t.type==="keydown";if(a&&t.repeat)return;const i=document.activeElement;for(const[n,s]of ie){const r=a&&!s.free&&!!i&&i.contains(n.canvas);r&&!s.key&&!s.press&&(s.x=s.bodyX,s.y=0),s.key=r}G()};return window.addEventListener("keydown",no,!0),window.addEventListener("keyup",no,!0),window.addEventListener("focusout",()=>{for(const t of ie.values())t.key=!1;G()},!0),new MutationObserver(qt).observe(document.documentElement,{attributes:!0,attributeFilter:["class","data-theme","style","data-youyu-resizing"]}),new MutationObserver(qt).observe(document.body,{attributes:!0,attributeFilter:["data-theme"],subtree:!0}),window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change",qt),window.addEventListener("resize",qt,{passive:!0}),o.addEventListener("webglcontextlost",()=>{ut=!0;for(const t of qe)t.lost(),t.ctx.clearRect(0,0,t.canvas.width,t.canvas.height);for(const[t,a]of it){const i=Ke(t);t.held=!1,i&&a.moved&&(i.style.translate=""),i&&a.scaled&&(i.style.scale="")}it.clear(),jt(),Oo=void 0}),{add:t=>{qe.add(t),Yt=!0,G()},remove:t=>{qe.delete(t),ie.delete(t),Je.delete(t),t.button===!0&&(Yt=!0,G()),Ee.delete(t),oo.delete(t),t.near=void 0;const a=it.get(t);if(a){it.delete(t),t.held=!1;const s=Ke(t);s&&a.moved&&(s.style.translate=""),s&&a.scaled&&(s.style.scale="")}const i=le.get(t);i&&(le.delete(t),clearTimeout(i.timer),e.deleteTexture(i.pic.tex));const n=R.get(t);n&&(R.delete(t),e.deleteTexture(n.back.tex),e.deleteTexture(n.front.tex))},wake:G,light:(t,a)=>{t.button===!0||a?.press?zt(t,void 0,void 0,void 0,a?.on,a?.press===!0&&t.button!==!0):zt(t,void 0,void 0,a?.on??Ke(t)??void 0)},lit:t=>(Je.get(t)?.glow.x??0)>.004||(ie.get(t)?.glow.x??0)>.004,drive:t=>(pt.add(t),ut?jt():G(),()=>{pt.delete(t)}),resolveColor:xt}}let Oo;function ga(){return typeof window>"u"?null:(Oo===void 0&&(Oo=Ua()),Oo)}const la=1.08,Wa=1.04,ca=.08,Xa=6,$a=.25,jo=new WeakMap,qa=o=>jo.get(o)?.(),ha=.16,ua=.15,Do={x:24,y:20},Mo={amount:.5,in:30,out:5,even:4,back:12},Io={after:120,apart:50};let da=0,xa=0;function _a(o,e){const c=()=>{const u=Math.max(da,xa+Io.after)-performance.now();if(u>0)return o(window.setTimeout(c,u));da=performance.now()+Io.apart,o(0),e()};o(window.setTimeout(c,Io.after))}const $o=24,_o=128,Ga=`
${Na}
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
`;function qo(o,e){if(Object.is(o,e))return!0;if(Array.isArray(o)&&Array.isArray(e))return o.length===e.length&&o.every((h,d)=>qo(h,e[d]));if(!Se.isValidElement(o)||!Se.isValidElement(e)||o.type!==e.type||o.key!==e.key)return!1;const c=o.props,u=e.props;for(const h of new Set([...Object.keys(c),...Object.keys(u)])){const d=c[h],v=u[h];if(h==="children"){if(!qo(d,v))return!1}else if((h==="icon"||(d===null||typeof d!="object")&&typeof d!="function"||(v===null||typeof v!="object")&&typeof v!="function")&&!Object.is(d,v)&&!(typeof d=="function"&&typeof v=="function"))return!1}return!0}function Va(o){return Se.useSyncExternalStore(Aa,()=>Fa(o),()=>o??"default")}function Ha({children:o}){const[e,c]=Se.useState({look:o,turn:0}),u=Array.isArray(o);if(!u&&!qo(e.look,o)&&c({look:o,turn:e.turn+1}),u)return ye.jsx(ye.Fragment,{children:o.map((h,d)=>ye.jsx(Ha,{children:h},d))});if(e.turn===0||o===null||o===void 0||typeof o=="boolean")return ye.jsx(ye.Fragment,{children:o});if(typeof o=="string"||typeof o=="number"){const h=String(o);return ye.jsxs(ye.Fragment,{children:[ye.jsx("span",{"aria-hidden":!0,children:Array.from(h,(d,v)=>ye.jsx("span",{"data-glass-letter":"",style:{"--glass-c":v},children:d},v))},e.turn),ye.jsx("span",{className:"sr-only",children:h})]})}return ye.jsx("span",{"data-glass-in":"",style:{display:"inline-flex"},children:o},e.turn)}const Go="duration-[320ms] ease-[cubic-bezier(0.4,0,0.6,1)] motion-reduce:transition-none";function Ka({word:o,shown:e,keep:c=!1,children:u}){const h=Se.useRef(null),d=Se.useRef(null),[v,y]=Se.useState();if(Se.useLayoutEffect(()=>{const p=h.current,m=d.current;if(!p)return;const B=()=>{const z=parseFloat(getComputedStyle(p).width),I=m?parseFloat(getComputedStyle(m).width):0;z>0&&(I>0||!m)&&y(oe=>oe&&oe.word===z&&oe.icon===I?oe:{word:z,icon:I})};B();const A=new ResizeObserver(B);return A.observe(p),m&&A.observe(m),()=>A.disconnect()},[c]),c){const p=`max(var(--glass-open, 0), ${e?1:0})`;return ye.jsxs("span",{className:"inline-flex items-center",children:[u,ye.jsx("span",{"aria-hidden":!e,className:`block overflow-hidden transition-[width,opacity] ${Go}`,style:v?{width:`calc(${v.word}px * ${p})`,opacity:p}:{maxWidth:`calc(999px * ${p})`,opacity:p},children:ye.jsx("span",{ref:h,className:"block w-max ps-[var(--glass-gap,0.5em)] whitespace-nowrap",children:o})})]})}const C=v||e?"":"w-0",M=`col-start-1 row-start-1 transition-opacity ${Go}`;return ye.jsxs("span",{className:`relative grid items-center overflow-hidden transition-[width] ${Go}`,style:{width:v&&(e?v.word:v.icon)},children:[ye.jsx("span",{"aria-hidden":!e,className:`block ${M} ${C}`,style:{opacity:e?1:0},children:ye.jsx("span",{ref:h,className:"block w-max whitespace-nowrap",children:o})}),ye.jsx("span",{ref:d,"aria-hidden":e,className:`flex w-max items-center justify-self-start ${M}`,style:{opacity:e?0:1},children:u})]})}const Ho=new WeakSet;function Ja(o){const e=ga();if(!e||Ho.has(o))return;Ho.add(o);const c=new Map;let u=0;e.drive(h=>{let d=!1;const v=o.querySelectorAll("[data-glass-host]");for(const y of o.matches("[data-glass-host]")?[o,...v]:v){const C=y.getBoundingClientRect(),M=`${C.left.toFixed(2)}|${C.top.toFixed(2)}|${C.width.toFixed(2)}|${C.height.toFixed(2)}`;M!==c.get(y)&&(c.set(y,M),y.dispatchEvent(new Event("glass-measure")),d=!0)}return u=d?0:u+h,u<.25&&o.isConnected?!0:(Ho.delete(o),!1)})}function Ya(){return ye.jsx("style",{href:"liquid-glass",precedence:"default",children:Ga})}function Qa({material:o="clear",droplet:e="none",tint:c=.6,blur:u=0,backdrop:h,live:d=!1,slack:v=0,except:y,trigger:C,disabled:M=!1,swell:p=!0,pulse:m,pulseHold:B,pull:A=!0,restHeight:z,optics:I}){const oe=Se.useRef(null),re=Se.useRef(e),T=Math.max(0,typeof v=="number"?v:v.x??0),D=Math.max(0,typeof v=="number"?v:v.y??0),ke=typeof v=="object"&&!!v.fixedWidth,R=Se.useRef({tint:c,blur:u,optics:I,restHeight:z}),V=Se.useRef(null);Se.useEffect(()=>V.current?.(),[e,c,u,I,z]);const Me=Se.useRef(null),le=Se.useRef(B);Se.useLayoutEffect(()=>{re.current=e,R.current={tint:c,blur:u,optics:I,restHeight:z},le.current=B},[e,c,u,I,z,B]);const he=Se.useRef(null),ot=Se.useRef(e);Se.useEffect(()=>{const $=ot.current;ot.current=e,$!==e&&$!=="none"&&e!=="none"&&he.current?.()},[e]);const Ne=Se.useRef(m);return Se.useEffect(()=>{Object.is(Ne.current,m)||(Ne.current=m,Me.current?.())},[m]),Se.useEffect(()=>{const $=oe.current,S=$?.parentElement,K=$?.getContext("2d"),J=M?null:ga();if(!$||!S||!K||!J)return;const Le=o==="clear";let H=0,_=0,ae=!1,Lt=null,$t=null,Et=[1,1,1],$e=[[1,1,1],[1,1,1]],_e=null,At=1,x=null,Qt=!1,at=1,uo=!1,qe=!1,Ft=!1,ut=!1,Nt=!1;const g={canvas:document.createElement("canvas"),ctx:null,key:"",at:0,stale:!0,fill:"",size:"",lx:0,ly:0,sx:0,sy:0,pinned:[],painted:[],pins:[],rigid:!1,ex:0,ey:0,a:1,d:1,e:0,f:0,box:{left:0,top:0,right:0,bottom:0},read:"",scrolled:!1,timer:0,near:void 0},_t={x:0,v:0},Ve={x:0,v:0},xt={x:0,v:0},ge={x:1,v:0},se={x:0,v:0};let ie=[];const Gt=[],Ke=(Y,Ge,Pe,ze)=>{const De=`${Ge.toFixed(1)}|${Pe.toFixed(3)}|${ze.toFixed(3)}`;if(Gt[Y]===De)return;Gt[Y]=De;const Qe=ie[Y].el.style;Qe.setProperty("--glass-drop-x",`${Ge.toFixed(1)}px`),Qe.setProperty("--glass-drop-size",Pe.toFixed(3)),Qe.setProperty("--glass-drop-out",ze.toFixed(3))};let Zt=0,eo=0;const fo=[];let Ht=0,Pt=0,Je=0,Tt=!1;const zt=()=>{Tt=!1,ut?(Ve.v+=Do.x,xt.v+=Do.y):Je=ha};let dt=0,wt=0,it="",po="",mo="";const go=Y=>{it!==Y&&(it=Y,Y?S.style.setProperty("--glass-bend",Y):S.style.removeProperty("--glass-bend"))},xo=()=>1+2*Xa/Math.max(H,1),xe={canvas:$,ctx:K,dirty:!0,visible:!1,button:p,choices:R.current.optics?.pointerLight!==!1,pull:A&&p,grow:1,step:(Y,Ge)=>{if(Ge){_t.x=Ve.x=xt.x=_t.v=Ve.v=xt.v=0,se.x=ae&&re.current==="apart"?1:0,se.v=0;for(const ht of fo)ht.x=se.x,ht.v=0;return Ht=se.x?0:1,wt=ut?1:0,Pt=Je=dt=0,Tt=!1,go(""),ge.x=1,xe.grow=1,at!==1&&(xe.dirty=!0),at=1,!1}const Pe=Pt>0;Pt=Math.max(0,Pt-Y);const ze=Je>0;Je=Math.max(0,Je-Y);const De=ut||Pe||ze?1:0,Qe=Ft||p&&xe.held===!0||Pe,lt=Qe?Math.min(la,xo()):De?Math.min(Wa,xo()):1,pt=gt(_t,Qe?1:0,Mt.press,Y),bt=gt(Ve,De,Mt.hoverX,Y),Ze=gt(xt,De,Mt.hoverY,Y),Rt=gt(ge,lt,Mt.press,Y),ct=re.current==="apart"&&xe.visible&&!Ft,jt=ie.length>0;let He=ae?gt(se,ct?1:0,jt?ct?Mt.budBody:Mt.budIn:ct?Mt.dropletOut:Mt.dropletIn,Y):!1;eo=jt&&ct?eo+Y:0;for(let ht=0;ht<ie.length;ht++){const G=ct&&eo>=St.wait+(ht?St.lead+(ht-1)*St.stagger:0);(gt(fo[ht]??={x:0,v:0},G?1:0,G?Mt.budOut:Mt.budIn,Y)||ct&&!G)&&(He=!0)}Ht=O(Ht+(ct?-1:1)*Y*12),Tt&&(ct||se.x<ua)&&zt(),dt=O(dt+((Pe?1:0)-dt)*Math.min(1,Y*(Pe?Mo.in:Mo.out))),!Pe&&dt<.004&&(dt=0),wt=O(wt+(De-wt)*Math.min(1,Y*(De>wt?Mo.even:Mo.back)));const Xe=dt*Mo.amount*2*ca;go(dt?`${(1+Xe*(Ve.x-wt)*_/Math.max(H,1)).toFixed(4)} ${(1+Xe*(xt.x-wt)).toFixed(4)}`:""),xe.grow=ge.x;const Dt=1-at>.004;return at=Dt?at+(1-at)*Math.min(1,Y*14):1,pt||bt||Ze||Rt||He||Pe||ze||Tt||dt>0||Dt||Le&&d&&xe.visible},lens:Y=>{if(Y){H=S.offsetWidth,_=S.offsetHeight;const U=getComputedStyle(S),de=X=>X.endsWith("%")?Math.min(H,_)*parseFloat(X)/100:parseFloat(X)||0,ce=de(U.borderTopLeftRadius);Lt=ce>=Math.min(H,_)/2-.5?null:ce;const W=[ce,de(U.borderTopRightRadius),de(U.borderBottomRightRadius),de(U.borderBottomLeftRadius)];$t=Lt!==null&&W.some(X=>Math.abs(X-ce)>.01)?W:null;const me=ae,Oe=re.current==="none"?[]:[...S.children].filter(X=>X.hasAttribute("data-glass-drop"));ae=Oe.length>0,ie=Oe.length>1?Oe.map(X=>({x:X.offsetLeft+S.clientLeft+X.offsetWidth/2-H/2,y:X.offsetTop+S.clientTop+X.offsetHeight/2-_/2,r:X.offsetWidth/2,el:X})).sort((X,et)=>X.x-et.x).slice(0,4):[],Gt.length=0,Zt=ie.length?Math.max(0,H/2-(ie[0].x-ie[0].r-Math.max(0,ie[1].x-ie[1].r-ie[0].x-ie[0].r))):0,ae!==me&&J.wake();const Ae=J.resolveColor(Da(S.parentElement));if(Et=[Ae[0],Ae[1],Ae[2]],Le){const X=R.current.optics,et=.2126*Et[0]+.7152*Et[1]+.0722*Et[2],Be=X?.tintColor||getComputedStyle(S).getPropertyValue("--glass-tint").trim()||(et>.5?"":X?.dark?.tintColor??""),ne=Be?J.resolveColor(Be):null,j=ne?[ne[0],ne[1],ne[2]]:et>.5?[1,1,1]:[0,0,0],ve=.2126*j[0]+.7152*j[1]+.0722*j[2]>.5?"light":"dark";S.dataset.glassTone!==ve&&(S.dataset.glassTone=ve),Qt=ve==="dark",$e=[j,j];const q=Qt?{...X,...X?.dark}:X,Q=q?.borderColor&&(q.borderAlpha??0)>0?J.resolveColor(q.borderColor):null;_e=Q?[[Q[0],Q[1],Q[2]],[Q[0],Q[1],Q[2]]]:null,At=Q?O((q?.borderAlpha??0)*Q[3]):1;const Ie=(q?.outlineAlpha??0)>0?J.resolveColor(q?.outlineColor||"#000000"):null;x=Ie?{color:[Ie[0],Ie[1],Ie[2]],alpha:O((q?.outlineAlpha??0)*Ie[3])}:null,at=1,qe=!0}else{const X="glassReady"in S.dataset,et=S.style.transition;S.style.transition="none",X&&delete S.dataset.glassReady;const Be=getComputedStyle(S),ne=J.resolveColor(Be.backgroundColor),j=Be.borderTopStyle==="solid"&&parseFloat(Be.borderTopWidth)||0,ve=J.resolveColor(Be.borderTopColor),q=Be.backgroundImage!=="none"||Be.borderTopStyle!=="solid"&&Be.borderTopStyle!=="none";X&&(S.dataset.glassReady="",getComputedStyle(S).backgroundColor),S.style.transition=et;const Q=co(Et,[ne[0],ne[1],ne[2]],ne[3]),Ie=j>0&&ve[3]>.02?co(Q,[ve[0],ve[1],ve[2]],ve[3]):null;uo=q||ne[3]<.02&&!Ie;const Z=qe?co($e[0],$e[1],at):Q,ro=qe&&_e?co(_e[0],_e[1],at):Ie??Q,Kt=qe&&(Z.some((Ot,It)=>Math.abs(Ot-Q[It])>.004)||!!_e!=!!Ie);$e=[Z,Q],_e=Ie?[ro,Ie]:null,at=Kt?0:1,qe=!0,Kt&&J.wake()}}if(H<2||_<2)return null;if(uo)return Nt&&(Nt=!1,delete S.dataset.glassReady),null;const Ge=O(_t.x,-.12,1.15),Pe=Math.max(.5,ge.x),ze=je(1,Math.min(la,xo()),Ge)/Pe,De=_*ca/Pe,Qe=ie.length>0,lt=ae?O(se.x,0,Qe?1.2:1.06):0,pt=Qe?Zt*lt:_*(1+$a)*lt,bt=Math.max(1,R.current.restHeight??_),Ze=_/2*ze+De*xt.x,Rt=(H/2-_/2)*ze+De*je(Ve.x-xt.x,Ve.x*.5,kt(0,.15,lt)),ct=Qe?Math.ceil((ie[ie.length-1].x-(H/2-Zt))*St.overshoot)+2:0,jt=Math.max(H/2*ze+De*Ve.x,!Qe&&lt>.001?Rt+Ze:0),He=xe.pulled?.sx??1,Xe=xe.pulled?.sy??1,Dt=He===1&&Xe===1?0:Math.max(H,_)<=be.smallUntil?be.smallStretchMax:be.stretchMax,ht=p?Math.ceil(ma(_)/4)+3:0,G=R.current.optics,qt=(G?.shadow??1)>0,bo=(p?34:34*.6)*Math.max(.05,G?.shadowSoftness??1)*1.5,vo=((p?22:22*.5)*Math.max(0,G?.shadowOffset??1)*1.6+bo)/So,ao=qt&&(G?.shadowSoftness??1)>1?Math.ceil(bt*bo/So)+8:0,so=G?.bendMode!=="bezel"?0:G.bendDepth===void 0?Math.min(.3*Math.min(H,_),36):O(G.bendDepth)*Math.min(H,_)/2,Vt=so>0?{depth:so,bend:(G?.refraction??2)*.5*so,zoom:G?.zoom,split:.2*Math.max(0,G?.dispersion??.6),shine:G?.rimShine}:void 0,no=Vt&&Vt.bend<0?Math.ceil(-Vt.bend)+2:0,t=Math.max(8,Math.ceil(jt*(1+Dt)-H/2+2),ht,ct,ao,no),a=Math.max(10,Math.ceil(Ze*(1+Dt)-_/2+2),ht,Math.ceil(ao/3),no),i=Math.max(qt?Math.round(bt*Math.max(.8,vo+.08)+4)+(ao?8:0):a,no),n=a+(T>0||D>0?($o-(Math.ceil(_)+a+i)%$o)%$o:0),s=T>0&&!ke?(_o-(Math.ceil(H)+2*t)%_o)%_o:0,r=`${t+H/2}px ${n+_/2}px`,l=He===1&&Xe===1?"":`${(1/He).toFixed(6)} ${(1/Xe).toFixed(6)}`;(l!==po||l&&r!==mo)&&($.style.transformOrigin=mo=r,$.style.scale=po=l);const f=S.getBoundingClientRect(),b=O(_t.x),w=bt/So,k=je(So*.42,62,b),N=Lt===null?999:Lt*(Ze/(_/2)),L=$t?$t.map(U=>U*(Ze/(_/2))):void 0,{tint:P,blur:te,optics:F}=R.current,ue=Math.max(O(F?.light??1,0,3),1e-4),Te=_*.34*Xe*kt(0,.15,lt)*(1-kt(.8,1,lt)),Re=Math.hypot(Ze*Xe,pt*ze*He/2)-Ze*Xe,Ue=Qe?ie.flatMap((U,de)=>{const ce=Math.min(fo[de]?.x??0,1+St.overshoot),W=je(St.seed,1,kt(0,Math.min(1,St.grown+de*St.grownStep),ce)),me=je(je(ie[0].x,U.x,O(St.from)),U.x,ce);if(Ke(de,me-U.x,W,O(ce)),ce<=.001)return[];const Oe=bt*St.softness*kt(0,.15,ce)*(1-kt(.8,1,ce));return[{x:me,y:U.y,r:U.r*W,k:Oe*(1-.6*Ht)}]}):void 0;return{left:-t-S.clientLeft,top:-n-S.clientTop,width:H+2*t+s,height:_+n+i,unit:w,cx:t+H/2,cy:n+_/2,hx:((H/2-pt/2)*ze+De*Ve.x)*He,hy:Ze*Xe,radius:N,corners:L,bodyX:-pt/2*ze*He,droplets:Ue,droplet:!Qe&&lt>.001?{x:Rt*He,r:Ze*Xe,k:je(Te,Math.min(Te,4*Re),Ht)}:void 0,bevel:(Lt===null?k:Math.min(k,N/w*1.2))*Math.max(.05,F?.bevel??1),band:Lt===null||ae?void 0:k*.35*Math.max(.05,F?.bendDepth??1),shadow:.12*je(.55,1,b)*Math.max(0,F?.shadow??1)/ue,shadowSoftness:34*je(.6,1,b)*Math.max(.05,F?.shadowSoftness??1),shadowOffset:22*je(.5,1,b)*Math.max(0,F?.shadowOffset??1),shadowFlush:F?.shadowFlush,strength:ue,tune:F&&{rim:F.rim,rimWidth:F.rimWidth,fresnel:F.fresnel,inner:F.inner,reflection:F.reflection,caustic:F.caustic,mirror:F.mirror,bendCurve:F.bendCurve,bendDepth:F.bendDepth,saturation:F.saturation,frostEdge:F.frostEdge},color:co($e[0],$e[1],at),border:_e?co(_e[0],_e[1],at):void 0,borderAlpha:Le?At:void 0,borderWidth:Le?F?.borderWidth:void 0,outline:Le&&x?{...x,width:Math.max(0,F?.outlineWidth??1)}:void 0,surface:Et,edgeClear:.2,cursorLight:F?.cursorLight??!0,pointerLight:F?.pointerLight??!0,reflection:Le?{height:bt,live:d,paint:(U,de)=>{const ce=S.getBoundingClientRect(),W={left:ce.left+(ce.width-H)/2-t,top:ce.top+(ce.height-_)/2-n,width:H+2*t+s,height:_+n+i};Ca(U,(h?S.closest(h):null)??document.body,W,de,{skip:me=>me===S||me.hasAttribute("data-glass-skip")||!!y&&me.matches(y),onStale:We})}}:void 0,refraction:Le?{paint:U=>{U.translate(t,n);const de=Pa(Et),ce=de!==g.fill;g.fill=de,U.fillStyle=de,U.fillRect(-t,-n,H+2*t+s,_+n+i);const W=(h?S.closest(h):null)??document.body,me=S.getBoundingClientRect(),Oe=me.left+(me.width-H)/2,Ae=me.top+(me.height-_)/2,X=U.canvas,et=`${X.width}:${X.height}:${Math.round(Oe*2)}:${Math.round(Ae*2)}:${Math.round(scrollX)}:${Math.round(scrollY)}`,Be=performance.now();g.ctx||(g.ctx=g.canvas.getContext("2d"));const ne={left:Oe-t,top:Ae-n,right:Oe+H+t,bottom:Ae+_+i},j=Oe-g.lx+scrollX-g.sx,ve=Ae-g.ly+scrollY-g.sy,q=g.pinned.filter(Ce=>{const tt=Ce.getBoundingClientRect();return tt.width>0&&tt.height>0&&tt.right>ne.left&&tt.left<ne.right&&tt.bottom>ne.top&&tt.top<ne.bottom}),Q=scrollX===g.sx&&scrollY===g.sy?q.every(Ce=>g.painted.includes(Ce)):g.rigid&&!q.length&&!g.pins.some(Ce=>Ce.right>j-t&&Ce.left<j+H+t&&Ce.bottom>ve-n&&Ce.top<ve+_+i),Ie=!d&&Q&&g.size===`${X.width}:${X.height}`&&Math.abs(j)<.05&&Math.abs(ve)<.05,Z=U.getTransform(),ro=et!==g.key,Kt=!d&&g.ex+g.ey>0&&Q&&Z.a===g.a&&Z.d===g.d&&j-t>g.box.left-.05&&ve-n>g.box.top-.05&&j+H+t<g.box.right+.05&&ve+_+i<g.box.bottom+.05,Ot=g.scrolled;g.scrolled=!1,g.near!==xe.near&&(g.near=xe.near,g.stale=!0);const It=Be-g.at>(d?12:120),yo=Ie&&Ot,io=!!g.ctx&&(g.stale||(Kt?ce:ro&&!Ie||It&&!yo));if(clearTimeout(g.timer),g.timer=0,g.ctx&&io){g.stale=!1,g.key=et,g.at=Be,g.size=`${X.width}:${X.height}`,g.lx=Oe,g.ly=Ae,g.sx=scrollX,g.sy=scrollY;const Ce=d?0:T,tt=d?0:D,nt=Math.round(Ce*Z.a),Jt=Math.round(tt*Z.d);g.ex=nt,g.ey=Jt,g.a=Z.a,g.d=Z.d,g.e=Z.e,g.f=Z.f,g.box={left:-t-Ce,top:-n-tt,right:H+t+Ce,bottom:_+i+tt};const Fo={left:ne.left-Ce,top:ne.top-tt,right:ne.right+Ce,bottom:ne.bottom+tt};(g.canvas.width!==X.width+2*nt||g.canvas.height!==X.height+2*Jt)&&(g.canvas.width=X.width+2*nt,g.canvas.height=X.height+2*Jt);const Fe=g.ctx;Fe.setTransform(1,0,0,1,0,0),Fe.clearRect(0,0,g.canvas.width,g.canvas.height),Fe.setTransform(Z.a,Z.b,Z.c,Z.d,Z.e+nt,Z.f+Jt);const E={pinned:[],touched:!1,loose:!1};pa(Fe,W,{origin:{left:Oe,top:Ae},region:Fo,pinnedIn:ne,skip:we=>we===S||we.hasAttribute("data-glass-skip")||!!xe.near?.includes(we)||!!y&&we.matches(y),onStale:()=>{g.stale=!0,xe.dirty=!0,J.wake()},found:E}),g.pinned=E.pinned,g.rigid=!E.loose,g.painted=[],g.pins=[];for(const we of E.touched?E.pinned:[]){const pe=we.getBoundingClientRect();pe.width>0&&pe.height>0&&pe.right>ne.left&&pe.left<ne.right&&pe.bottom>ne.top&&pe.top<ne.bottom&&(g.painted.push(we),g.pins.push({left:pe.left-Oe,top:pe.top-Ae,right:pe.right-Oe,bottom:pe.bottom-Ae}))}}U.save(),U.setTransform(1,0,0,1,0,0);const st=Kt&&!io,fe=st?-Math.round(g.ex+g.a*j+g.e-Z.e):-g.ex,vt=st?-Math.round(g.ey+g.d*ve+g.f-Z.f):-g.ey;U.drawImage(g.canvas,fe,vt),U.restore(),(st?!Ie||!Ot&&Be-g.at>Io.after:yo&&It&&!io)&&_a(Ce=>g.timer=Ce,()=>{g.stale=!0,xe.repaint=!0,J.wake()});const Ut=`${X.width}:${X.height}:${fe}:${vt}`,mt=Ut!==g.read;return g.read=Ut,st&&mt&&(xa=Be),io||ce||mt},refract:je(44,37,b)*Math.max(0,F?.refraction??1),magnify:Math.max(0,F?.magnify??0),dispersion:Math.max(0,F?.dispersion??.12),blurCenter:Math.max(0,F?.clearBlur??.35),blurEdge:Math.max(0,F?.clearBlurEdge??2.2),frost:O(Qt?F?.dark?.tint??P:P),blur:te,blurMix:F?.frostMix,radial:F?.bendMode==="radial"?.065*Math.max(0,F?.refraction??1):void 0,bezel:Vt}:void 0,screenX:f.left+f.width/2,screenY:f.top+f.height/2,scale:f.width/Math.max(H*He,.001)}},drawn:()=>{Nt||(Nt=!0,S.dataset.glassReady="")},lost:()=>{delete S.dataset.glassReady,xe.grow=1}},wo=()=>S.matches(":disabled, [aria-disabled='true']"),We=()=>{xe.dirty=!0,J.wake()};V.current=We,he.current=()=>{!p||S.matches(":disabled")||(ae&&re.current==="merged"&&se.x>=ua?Tt=!0:zt(),We())},Me.current=()=>{!p||S.matches(":disabled")||(ut&&(Ve.v+=Do.x,xt.v+=Do.y),Pt=Math.max(0,le.current??ha),J.light(xe),We())},jo.set(S,()=>{J.light(xe),We()});const Ro=()=>jo.delete(S),Bo=()=>{!p||wo()||(Ft=!0,J.wake())},ft=()=>{Ft=!1,J.wake()},to=Y=>{!p||Y.pointerType!=="mouse"||wo()||(ut=!0,We())},Co=()=>{Ft=!1,ut=!1,We()},Ee=(C?S.closest(C):null)??S;Ee!==S&&(xe.pressArea=Ee),Ee.addEventListener("pointerdown",Bo),Ee.addEventListener("pointerup",ft),Ee.addEventListener("pointercancel",ft),Ee.addEventListener("pointerenter",to),Ee.addEventListener("pointerleave",Co);const oo=new IntersectionObserver(([Y])=>{xe.visible=Y.isIntersecting,We()});oo.observe(S);const Yt=new ResizeObserver(We);Yt.observe(S),S.addEventListener("glass-measure",We);const Lo=new MutationObserver(We);Lo.observe(S,{childList:!0,attributes:!0,attributeFilter:["class","disabled","aria-pressed","aria-checked","aria-selected","aria-expanded","data-state"]});const Ao=Y=>{const Ge=Y.target instanceof Element?Y.target:null;if(!Ge)g.scrolled=!0;else if(Ge.contains(S))g.stale=!0;else{const Pe=Ge.getBoundingClientRect(),ze=$.getBoundingClientRect();if(!(Pe.right>ze.left&&Pe.left<ze.right&&Pe.bottom>ze.top&&Pe.top<ze.bottom))return}xe.repaint=!0,J.wake()};return Le&&addEventListener("scroll",Ao,{passive:!0,capture:!0}),J.add(xe),()=>{J.remove(xe),clearTimeout(g.timer),K.clearRect(0,0,$.width,$.height),oo.disconnect(),Yt.disconnect(),S.removeEventListener("glass-measure",We),Lo.disconnect(),removeEventListener("scroll",Ao,{capture:!0}),Ee.removeEventListener("pointerdown",Bo),Ee.removeEventListener("pointerup",ft),Ee.removeEventListener("pointercancel",ft),Ee.removeEventListener("pointerenter",to),Ee.removeEventListener("pointerleave",Co),delete S.dataset.glassReady,delete S.dataset.glassTone,S.style.removeProperty("--glass-bend");for(const Y of ie)for(const Ge of["--glass-drop-x","--glass-drop-size","--glass-drop-out"])Y.el.style.removeProperty(Ge);$.style.scale="",V.current=null,Me.current=null,he.current=null,Ro()}},[o,h,d,T,D,ke,y,C,M,p,A]),ye.jsxs(ye.Fragment,{children:[ye.jsx(Ya,{}),ye.jsx("canvas",{ref:oe,"aria-hidden":!0,style:{position:"absolute",zIndex:-1,maxWidth:"none",pointerEvents:"none",width:0,height:0}})]})}export{Ga as GLASS_CSS,Go as GLASS_REVEAL,Qa as GlassLayer,Ka as GlassReveal,Ya as GlassStyles,Ha as GlassSwap,Qa as default,Ja as followGlass,qa as lightGlass,Va as useGlassTempo,_a as whenSettled};
