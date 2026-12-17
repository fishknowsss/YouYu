import{r as ye,j as be}from"./react-md25gS4K.js";const Bo=o=>!!o&&o!=="transparent"&&!/rgba\(.*,\s*0\)$/.test(o)&&!/\/\s*0\)$/.test(o);function Xt(o,e){const c=[];let u=0,h=0;for(let d=0;d<o.length;d++){const b=o[d];b==="("?u++:b===")"?u--:b===e&&u===0&&(c.push(o.slice(h,d)),h=d+1)}return c.push(o.slice(h)),c.map(d=>d.trim()).filter(Boolean)}const Lo=(o,e)=>o.endsWith("%")?e*parseFloat(o)/100:parseFloat(o)||0;function mo(o,e){if(!o)return e/2;const c=/^calc\(([-\d.]+)% ([+-]) ([\d.]+)px\)$/.exec(o);return c?e*Number(c[1])/100+(c[2]==="-"?-1:1)*Number(c[3]):/^-?[\d.]/.test(o)?Lo(o,e):o==="left"||o==="top"?0:o==="right"||o==="bottom"?e:e/2}function Ko(o,e,c){let[u,h,d,b]=Xt(o," ");return b?[u==="right"?e-mo(h,e):mo(h,e),d==="bottom"?c-mo(b,c):mo(b,c)]:((u==="top"||u==="bottom"||h==="left"||h==="right")&&([u,h]=[h,u]),[mo(u,e),mo(h,c)])}const Qo=new WeakMap;function wo(o,e=""){const c=Qo.get(o);if(c&&c.key===e)return c.ok;let u=!1;try{const h=document.createElement("canvas");h.width=h.height=1;const d=h.getContext("2d",{willReadFrequently:!0});d&&(d.drawImage(o,0,0,1,1),d.getImageData(0,0,1,1),u=!0)}catch{}return Qo.set(o,{key:e,ok:u}),u}const Wo=new WeakMap;function Jo(o,e){if(o.complete)return o.naturalWidth>0;if(!e)return!1;let c=Wo.get(o);if(!c){const u=c=new Set;Wo.set(o,u),o.addEventListener("load",()=>{Wo.delete(o),u.forEach(h=>h())},{once:!0})}return c.add(e),!1}const ba=o=>{try{const e=new URL(o,location.href);return e.protocol==="data:"||e.protocol==="blob:"||e.origin===location.origin}catch{return!1}},zo=new Map;function pa(o){let e=zo.get(o);return e||(zo.size>200&&zo.clear(),e=new Image,ba(o)||(e.crossOrigin="anonymous"),e.decoding="async",e.src=o,zo.set(o,e)),e}function Zo(o,e,c,u,h,d,b){const v=b.objectFit;let L=h.w,M=h.h;if(v!=="fill"){const F=Math.min(h.w/c,h.h/u),z=v==="cover"?Math.max(h.w/c,h.h/u):v==="none"?1:v==="scale-down"?Math.min(1,F):F;L=c*z,M=u*z}const[p,g]=Ko(b.objectPosition,h.w-L,h.h-M),B=d>0||L>h.w+.5||M>h.h+.5;B&&(o.save(),o.beginPath(),o.roundRect(h.x,h.y,h.w,h.h,d),o.clip()),o.drawImage(e,h.x+p,h.y+g,L,M),B&&o.restore()}const ea=new WeakMap;let ta=!1;function va(o,e,c,u,h,d){if(ta)return;const b=`${c}|${d}|${Math.round(u.w)}x${Math.round(u.h)}`;let v=ea.get(e);if(!v||v.key!==b){const L=e.cloneNode(!0),M=[e,...e.querySelectorAll("*")],p=[L,...L.querySelectorAll("*")];M.forEach((B,F)=>{const z=getComputedStyle(B),U=p[F];U.removeAttribute("class"),U.style.fill=z.fill,U.style.stroke=z.stroke,U.style.animation="none"}),L.setAttribute("xmlns","http://www.w3.org/2000/svg"),L.setAttribute("width",String(u.w)),L.setAttribute("height",String(u.h)),L.style.color=c;const g=new Image;g.src=`data:image/svg+xml;charset=utf-8,${encodeURIComponent(new XMLSerializer().serializeToString(L))}`,v={key:b,image:g},ea.set(e,v)}Jo(v.image,h)&&(wo(v.image)?o.drawImage(v.image,u.x,u.y,u.w,u.h):ta=!0)}function oa(o,e){const c=[];for(const u of o){const h=Xt(u," "),d=[];for(;h.length&&/^-?[\d.]+(%|px)$/.test(h[h.length-1]);)d.unshift(h.pop());if(!h.length)continue;const b=h.join(" ").replace(/currentcolor/gi,e);d.length||c.push({color:b,at:null,px:!1});for(const v of d)c.push({color:b,at:parseFloat(v),px:v.endsWith("px")})}return c.length>1?c:null}function ya(o,e){const c=/^url\((['"]?)(.*)\1\)$/.exec(o);if(c)return{kind:"url",src:c[2]};const u=/^(repeating-)?(linear|radial)-gradient\(([\s\S]*)\)$/.exec(o);if(!u)return null;const h=!!u[1],d=Xt(u[3],","),b=d[0]??"",v=b.replace(/\bin\s+[\w-]+(\s+\w+\s+hue)?/i,"").trim(),L=v===""&&b!=="";if(u[2]==="linear"){let z=Math.PI,U="",oe=L;if(/^to\s/.test(v)){const T=/top/.test(v)?"t":/bottom/.test(v)?"b":"",D=/left/.test(v)?"l":/right/.test(v)?"r":"";T&&D?U=T+D:z={t:0,r:Math.PI/2,b:Math.PI,l:Math.PI*1.5}[T||D]??Math.PI,oe=!0}else if(/^-?[\d.]+(deg|grad|rad|turn)$/.test(v)){const T=parseFloat(v);z=v.endsWith("turn")?T*Math.PI*2:v.endsWith("grad")?T*Math.PI/200:v.endsWith("rad")?T:T*Math.PI/180,oe=!0}const ne=oa(oe?d.slice(1):d,e);return ne&&{kind:"linear",repeating:h,stops:ne,angle:z,corner:U}}const M=L||/^(circle|ellipse|closest-|farthest-|at\s|-?[\d.]+(px|%))/.test(v),[p="",g="center"]=M?v.split(/\s*\bat\s+/):[],B=p.match(/-?[\d.]+(px|%)/g)??[],F=oa(M?d.slice(1):d,e);return F&&{kind:"radial",repeating:h,stops:F,circle:/circle/.test(p)||B.length===1,extent:/(closest|farthest)-(side|corner)/.exec(p)?.[0]??"farthest-corner",size:B,at:g}}const Do=new Map;function Ma(o){const e=o.backgroundImage,c=/currentcolor/i.test(e)?`${e}|${o.color}`:e;let u=Do.get(c);return u||(Do.size>300&&Do.clear(),u=Xt(e,",").map(h=>ya(h,o.color)),Do.set(c,u)),u}function aa(o){const e=/^rgba?\(\s*([\d.]+)\s*,\s*([\d.]+)\s*,\s*([\d.]+)/.exec(o);if(e)return`rgba(${e[1]}, ${e[2]}, ${e[3]}, 0)`;const c=/^([a-z-]+\([^/)]+?)\s*(\/[^)]*)?\)$/.exec(o);return c?`${c[1]} / 0)`:o}function sa(o,e,c,u=1){const h=o.map(p=>p.at===null?null:p.px?p.at/Math.max(e,1e-6):p.at/100);h[0]===null&&(h[0]=0),h[h.length-1]===null&&(h[h.length-1]=1);for(let p=1;p<h.length;p++){if(h[p]===null){let g=p;for(;h[g]===null;)g++;const B=h[p-1],F=Math.max(h[g],B);for(let z=p;z<g;z++)h[z]=B+(F-B)*(z-p+1)/(g-p+1)}h[p]=Math.max(h[p],h[p-1])}let d=[];o.forEach((p,g)=>{const B=h[g],F=o[g-1],z=o[g+1],U=!Bo(p.color),oe=U&&!!F&&Bo(F.color),ne=U&&!!z&&Bo(z.color);oe&&d.push([B,aa(F.color)]),ne&&d.push([B,aa(z.color)]),!oe&&!ne&&d.push([B,p.color])});let b=d[0][0],v=d[d.length-1][0];const L=v-b;if(c&&L>1e-4){const p=Math.floor(-b/L),g=Math.ceil((u-b)/L)-p;if(g>200)return null;const B=d;d=[];for(let F=p;F<p+g;F++)for(const[z,U]of B)d.push([z+F*L,U]);b+=p*L,v=b+g*L}const M=Math.max(v-b,.02/Math.max(e,1e-6));return{from:b,to:b+M,stops:d.map(([p,g])=>[Math.min(1,Math.max(0,(p-b)/M)),g])}}function Sa(o,e,c,u){if(e.kind==="linear"){let z=e.angle;if(e.corner){const K=Math.atan2(u,c);z={tr:K,br:Math.PI-K,bl:Math.PI+K,tl:-K}[e.corner]??K}const U=Math.sin(z),oe=Math.cos(z),ne=Math.abs(c*U)+Math.abs(u*oe),T=sa(e.stops,ne,e.repeating);if(!T)return;const D=K=>c/2+U*ne*(K-.5),Me=K=>u/2-oe*ne*(K-.5),R=o.createLinearGradient(D(T.from),Me(T.from),D(T.to),Me(T.to));for(const[K,ve]of T.stops)R.addColorStop(K,ve);o.fillStyle=R,o.fillRect(0,0,c,u);return}const[h,d]=Ko(e.at,c,u),b=[Math.abs(h),Math.abs(c-h)],v=[Math.abs(d),Math.abs(u-d)],L=e.extent.startsWith("closest")?Math.min:Math.max;let M=L(...b),p=L(...v);if(e.size.length?(M=Lo(e.size[0],c),p=e.size[1]?Lo(e.size[1],u):M):e.circle?M=p=e.extent.endsWith("corner")?Math.hypot(M,p):L(M,p):e.extent.endsWith("corner")&&(M*=Math.SQRT2,p*=Math.SQRT2),M<.01||p<.01)return;const g=sa(e.stops,M,e.repeating,Math.hypot(Math.max(...b)/M,Math.max(...v)/p));if(!g)return;const B=Math.max(0,M*g.from),F=o.createRadialGradient(0,0,B,0,0,Math.max(M*g.to,B+.001));for(const[z,U]of g.stops)F.addColorStop(z,U);o.save(),o.translate(h,d),o.scale(1,p/M),o.fillStyle=F,o.fillRect(-h,-d*M/p,c,u*M/p),o.restore()}function ka(o,e,c,u,h){const d=Ma(e),b=Xt(e.backgroundSize,","),v=Xt(e.backgroundPosition,","),L=Xt(e.backgroundRepeat,",");for(let M=d.length-1;M>=0;M--){const p=d[M];if(!p)continue;let g=null,B=c.w,F=c.h;if(p.kind==="url"){if(g=pa(p.src),!Jo(g,h)||!wo(g))continue;B=g.naturalWidth,F=g.naturalHeight}const z=b[M%b.length]??"auto";if(z==="cover"||z==="contain"){const X=(z==="cover"?Math.max:Math.min)(c.w/B,c.h/F);B*=X,F*=X}else{const[X="auto",k="auto"]=Xt(z," "),J=B/F;X!=="auto"&&(B=Lo(X,c.w)),k!=="auto"&&(F=Lo(k,c.h)),g&&X!=="auto"&&k==="auto"&&(F=B/J),g&&X==="auto"&&k!=="auto"&&(B=F*J)}if(!(B>=.5&&F>=.5))continue;const[U,oe]=Ko(v[M%v.length]??"0% 0%",c.w-B,c.h-F),ne=L[M%L.length]??"repeat",[T,D=T]=ne.split(" "),Me=ne!=="repeat-y"&&T!=="no-repeat",R=ne!=="repeat-x"&&D!=="no-repeat",K=c.x+U,ve=c.y+oe,ie=Me?Math.floor((u.x-K)/B):0,le=Me?Math.floor((u.x+u.w-K-.01)/B):0,tt=R?Math.floor((u.y-ve)/F):0,Ae=R?Math.floor((u.y+u.h-ve-.01)/F):0;if(!((le-ie+1)*(Ae-tt+1)>400))try{for(let X=tt;X<=Ae;X++)for(let k=ie;k<=le;k++)o.save(),o.translate(K+k*B,ve+X*F),g?o.drawImage(g,0,0,B,F):Sa(o,p,B,F),o.restore()}catch{o.restore()}}}function Ea(o,e,c,u,h,d,b,v){const L=e.textContent??"";let M=L.replace(/\s+/g," ").trim();if(!M)return;v.selectNodeContents(e);const p=[...v.getClientRects()].filter(D=>D.width>.5);if(!p.some(b))return;const g=c.textTransform;g==="uppercase"?M=M.toLocaleUpperCase(d):g==="lowercase"?M=M.toLocaleLowerCase(d):g==="capitalize"&&(M=M.replace(/(^|\s)(\S)/g,(D,Me,R)=>Me+R.toUpperCase()));const B=c.direction==="rtl";o.font=`${c.fontStyle} ${c.fontWeight} ${c.fontSize} ${c.fontFamily}`,"letterSpacing"in o&&(o.letterSpacing=c.letterSpacing==="normal"?"0px":c.letterSpacing),o.direction=B?"rtl":"ltr",o.textAlign="left",o.fillStyle=c.color,o.textBaseline="alphabetic";const F=o.measureText("Hgİş"),z=F.fontBoundingBoxAscent,U=F.fontBoundingBoxDescent,oe=o.measureText(" ").width,ne=M.split(" ");let T=0;p.forEach((D,Me)=>{let R="";if(Me===p.length-1)R=ne.slice(T).join(" ");else for(;T<ne.length;){const ie=R?`${R} ${ne[T]}`:ne[T];if(R&&o.measureText(ie).width>D.width+1)break;R=ie,T++}if(!R||!b(D))return;const K=Me===0&&!B&&/^\s/.test(L)&&D.width-o.measureText(R).width>oe*.5?oe:0,ve=D.top-h+(D.height-(z+U))/2+z;o.fillText(R,D.left-u+K,ve)})}let Ft;function Ta(o,e,c,u){const h=o.getTransform(),d=h.a,b=h.d,v=Math.max(0,Math.floor(e.x*d+h.e)),L=Math.max(0,Math.floor(e.y*b+h.f)),M=Math.min(o.canvas.width,Math.ceil((e.x+e.w)*d+h.e))-v,p=Math.min(o.canvas.height,Math.ceil((e.y+e.h)*b+h.f))-L;if(M<1||p<1)return;const g=Math.ceil(u*d*3);Ft??=document.createElement("canvas"),Ft.width=M+2*g,Ft.height=p+2*g;const B=Ft.getContext("2d");B&&(B.imageSmoothingEnabled=!1,B.drawImage(o.canvas,v,L,M,p,g,g,M,p),B.drawImage(Ft,g,g,1,p,0,g,g,p),B.drawImage(Ft,g+M-1,g,1,p,g+M,g,g,p),B.drawImage(Ft,0,g,M+2*g,1,0,0,M+2*g,g),B.drawImage(Ft,0,g+p-1,M+2*g,1,0,g+p,M+2*g,g),o.save(),o.beginPath(),o.roundRect(e.x,e.y,e.w,e.h,c),o.clip(),o.setTransform(1,0,0,1,0,0),o.globalAlpha=1,o.clearRect(v,L,M,p),o.filter=`blur(${u*d}px)`,o.drawImage(Ft,v-g,L-g),o.restore())}function Ra(o,e){const c=o.position!=="static",u=(c||e)&&o.zIndex!=="auto"&&parseInt(o.zIndex,10)||0;return u?[u<0?0:3,u]:[c||o.opacity!=="1"||o.transform!=="none"||o.filter!=="none"||o.isolation==="isolate"||(o.backdropFilter||"none")!=="none"?2:1,0]}function Ba(o,e){if(!o||o==="none")return null;const c=/^path\((?:[a-z-]+\s*,\s*)?["'](.*)["']\)$/s.exec(o);if(c){const U=new Path2D;return U.addPath(new Path2D(c[1]),new DOMMatrix().translate(e.x,e.y)),U}const u=/^inset\((.*)\)$/s.exec(o);if(!u)return null;const[h,d=""]=u[1].split(/\s+round\s+/),b=(U,oe)=>U.endsWith("%")?parseFloat(U)/100*oe:parseFloat(U)||0,v=h.trim().split(/\s+/),L=b(v[0],e.h),M=b(v[1]??v[0],e.w),p=b(v[2]??v[0],e.h),g=b(v[3]??v[1]??v[0],e.w),B=Math.max(0,e.w-g-M),F=Math.max(0,e.h-L-p),z=new Path2D;return z.roundRect(e.x+g,e.y+L,B,F,Math.min(d?b(d.trim().split(/\s+/)[0],Math.min(B,F)):0,B/2,F/2)),z}const na=o=>o.width<=0||o.height<=0||o.width<=1&&o.height<=1;let Xo;function Ca(o){if(Xo?.of===o)return Xo.is;let e;try{e=Intl.getCanonicalLocales(o)[0]}catch{}return Xo={of:o,is:e},e}function ga(o,e,c){const{origin:u,region:h,pinnedIn:d,skip:b,onStale:v,cacheKey:L=document.documentElement.className,found:M}=c,p=u.left,g=u.top,B=[],F=T=>!h||T.right>h.left&&T.left<h.right&&T.bottom>h.top&&T.top<h.bottom,z=Ca(document.documentElement.lang),U=document.createRange(),oe=(T,D,Me=!1,R=getComputedStyle(T),K)=>{if(b?.(T)||R.display==="none"||R.visibility==="hidden")return;const ve=D*Number(R.opacity);if(ve<.01)return;if(!Me&&T!==e&&(R.position==="fixed"||R.position==="sticky")){B.push({element:T,opacity:D}),M?.pinned.push(T);return}const ie=()=>{const X=/flex|grid/.test(R.display),k=[];for(const J of T.childNodes){if(!(J instanceof Element)){k.push({node:J,childStyle:null,layer:1,z:0});continue}const Q=getComputedStyle(J);let Be;if(Q.position!=="fixed"&&Q.position!=="sticky"&&Q.display!=="contents"&&(Be=J.getBoundingClientRect(),na(Be)||!F(Be)))continue;const[j,H]=Ra(Q,X);k.push({node:J,childStyle:Q,layer:j,z:H,rect:Be})}k.sort((J,Q)=>J.layer-Q.layer||J.z-Q.z);for(const{node:J,childStyle:Q,rect:Be}of k)Q?oe(J,ve,!1,Q,Be):J.nodeType===Node.TEXT_NODE&&(o.globalAlpha=ve,Ea(o,J,R,p,g,z,F,U))};if(R.display==="contents"){ie();return}const le=K??T.getBoundingClientRect();if(na(le)||!F(le))return;if(M){if(Me)M.touched=!0;else if(!M.loose){const X=T.style;M.loose=R.animationName!=="none"||R.backgroundImage!=="none"&&R.backgroundAttachment.includes("fixed")||!!X&&!!(X.transform||X.translate||X.rotate||X.scale)}}const tt={x:le.left-p,y:le.top-g,w:le.width,h:le.height},Ae=Ba(R.clipPath,tt);Ae&&(o.save(),o.clip(Ae));try{ne(T,R,le,tt,ve,ie)}finally{Ae&&o.restore()}},ne=(T,D,Me,R,K,ve)=>{const ie=Math.min(parseFloat(D.borderTopLeftRadius)||0,Me.width/2,Me.height/2),le=/blur\(([\d.]+)px\)/.exec(D.backdropFilter);le&&Ta(o,R,ie,Number(le[1])),o.globalAlpha=K;const tt=D.backgroundClip!=="text";if(tt&&Bo(D.backgroundColor)&&(o.beginPath(),o.roundRect(R.x,R.y,R.w,R.h,ie),o.fillStyle=D.backgroundColor,o.fill()),tt&&D.backgroundImage!=="none"){const k={...R};h&&(k.x=Math.max(R.x,h.left-p),k.y=Math.max(R.y,h.top-g),k.w=Math.min(R.x+R.w,h.right-p)-k.x,k.h=Math.min(R.y+R.h,h.bottom-g)-k.y);const J=D.backgroundAttachment.includes("fixed")?{x:-p,y:-g,w:innerWidth,h:innerHeight}:R;o.save(),o.beginPath(),o.roundRect(R.x,R.y,R.w,R.h,ie),o.clip(),ka(o,D,J,k,v),o.restore()}const Ae=parseFloat(D.borderTopWidth)||0;if(Ae>0&&D.borderTopStyle!=="none"&&Bo(D.borderTopColor)&&(o.beginPath(),o.roundRect(R.x+Ae/2,R.y+Ae/2,R.w-Ae,R.h-Ae,Math.max(0,ie-Ae/2)),o.lineWidth=Ae,o.strokeStyle=D.borderTopColor,o.setLineDash(D.borderTopStyle==="dashed"?[4,3]:[]),o.stroke(),o.setLineDash([])),T instanceof SVGSVGElement){va(o,T,D.color,R,v,L);return}if(T instanceof HTMLCanvasElement){T.width&&T.height&&wo(T)&&o.drawImage(T,R.x,R.y,R.w,R.h);return}if(T instanceof HTMLImageElement){const k=T.currentSrc||T.src;if(!k)return;const J=T.complete&&T.naturalWidth&&wo(T,k)?T:pa(k);Jo(J,v)&&wo(J,k)&&Zo(o,J,J.naturalWidth,J.naturalHeight,R,ie,D);return}if(T instanceof HTMLVideoElement){T.readyState>=2&&T.videoWidth&&wo(T,T.currentSrc)&&Zo(o,T,T.videoWidth,T.videoHeight,R,ie,D);return}const X=T!==e&&D.overflow!=="visible"&&T!==document.body&&T!==document.documentElement;X&&(o.save(),o.beginPath(),o.roundRect(R.x,R.y,R.w,R.h,ie),o.clip()),ve(),X&&o.restore()};oe(e,1);for(let T=0;T<B.length;T++){if(d){const D=B[T].element.getBoundingClientRect();if(!(D.right>d.left&&D.left<d.right&&D.bottom>d.top&&D.top<d.bottom))continue}oe(B[T].element,B[T].opacity,!0)}o.globalAlpha=1}function La(o,e,c,u,h){ga(o,e,{...h,origin:c,region:{left:c.left-u,top:c.top-u,right:c.left+c.width+u,bottom:c.top+c.height+u}})}function wt(o,e,{omega:c,zeta:u},h){const d=o.x-e;if(u>.9995){const L=o.v+c*d,M=Math.exp(-c*h);o.x=e+(d+L*h)*M,o.v=(o.v-c*L*h)*M}else{const L=c*Math.sqrt(1-u*u),M=(o.v+u*c*d)/L,p=Math.exp(-u*c*h),g=Math.cos(L*h),B=Math.sin(L*h),F=(d*g+M*B)*p;o.x=e+F,o.v=p*L*(M*g-d*B)-u*c*F}const b=Math.max(1,Math.abs(e)),v=Math.abs(o.x-e)<5e-4*b&&Math.abs(o.v)<.005*b;return v&&(o.x=e,o.v=0),!v}const Co={amount:3.55,stack:3,select:.45,selectReach:1.6,selectSpread:1.2,selectLeave:.5,reach:1.65,spread:3,hold:.2,riseSpeed:60,fadeSpeed:5.5,spreadSpeed:5,cover:.9,coverUntil:.1,coverFadeSpeed:10,halo:.35},te={line:1,band:.7,depth:.58,fall:1,soft:1,gain:1.8,dim:.65,under:.08,underFull:.24,reach:.55,reachMin:24,reachMax:96,near:.25,mid:.35,far:.4,bounce:.6,tint:1},jo={...Co,reach:.7,spread:.7,riseSpeed:24,coverUntil:.5};({...Co});({...jo});const Mt={strength:.3,strengthDark:.16,press:1,size:.9,sizeMin:36,sizeMax:180,rise:.24,riseBounce:.2,fade:.42},St={press:{omega:16,zeta:.6},hoverX:{omega:17,zeta:.42},hoverY:{omega:12,zeta:.34},dropletOut:{omega:5,zeta:.72},dropletIn:{omega:13,zeta:.7},budBody:{omega:9,zeta:.6},budOut:{omega:10.8,zeta:.75},budIn:{omega:31.46,zeta:1}},xe={smallUntil:72,smallReach:4,smallReachPerPx:.15,reach:3,reachPerPx:.04,reachMax:10,resistance:.55,follow:.18,followPerPx:5e-4,release:.5,releaseBounce:.42,stretch:.5,stretchPerSpeed:7e-5,stretchPerDrift:5e-5,smallStretchMax:.2,stretchMax:.12,driftIn:12,driftOut:10},$t={on:!0,reach:1.2,reachMin:2,reachMax:6,light:.07,lightFade:1};function ma(o){return Math.min(Math.max($t.reach*o,$t.reachMin),Math.max($t.reachMin,$t.reachMax))}const kt={wait:.117,lead:.05,stagger:.02,from:.5,seed:.35,grown:.55,grownStep:.05,overshoot:.06,softness:.26},$o=new WeakSet;let Aa="default";const ra=new Set;function Fa(o){return ra.add(o),()=>{ra.delete(o)}}const Na=o=>o??Aa,Pa=`[data-glass-tempo=quick]{--glass-swap-time:.25s;--glass-swap-ease:cubic-bezier(0.23,1,0.32,1);--glass-letter-time:.25s;--glass-letter-ease:cubic-bezier(0.23,1,0.32,1)}
[data-glass-tempo=default]{--glass-swap-time:.38s;--glass-swap-ease:cubic-bezier(.2,.8,.2,1);--glass-letter-time:.4s;--glass-letter-ease:ease-out}`;function ia(o,e,c=.55){return e>0?Math.sign(o)*e*(1-1/(Math.abs(o)*c/e+1)):0}const Ye=(o,e,c)=>o+(e-o)*c,O=(o,e=0,c=1)=>Math.max(e,Math.min(c,o)),Et=(o,e,c)=>{const u=O((c-o)/(e-o));return u*u*(3-2*u)},xo=(o,e,c)=>[Ye(o[0],e[0],c),Ye(o[1],e[1],c),Ye(o[2],e[2],c)],za=o=>`rgb(${Math.round(o[0]*255)} ${Math.round(o[1]*255)} ${Math.round(o[2]*255)})`,Da=o=>!!o&&o!=="transparent"&&!/rgba\(.*,\s*0\)$/.test(o)&&!/\/\s*0\)$/.test(o);function Oa(o){for(let e=o;e;e=e.parentElement){const c=getComputedStyle(e).backgroundColor;if(Da(c))return c}return getComputedStyle(document.documentElement).colorScheme.includes("dark")?"black":"white"}const Ro=120,la=["uDrops[0]","uDrops[1]","uDrops[2]","uDrops[3]"],Ia=`#version 300 es
in vec2 a;
void main() { gl_Position = vec4(a, 0.0, 1.0); }
`,Ua=`#version 300 es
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
`;function Wa(){const o=document.createElement("canvas"),e=o.getContext("webgl2",{alpha:!0,premultipliedAlpha:!0,antialias:!1});if(!e)return null;const c=(t,a)=>{const n=e.createShader(t);return n?(e.shaderSource(n,a),e.compileShader(n),n):null},u=c(e.VERTEX_SHADER,Ia),h=c(e.FRAGMENT_SHADER,Ua),d=e.createProgram();if(!u||!h||!d)return null;if(e.attachShader(d,u),e.attachShader(d,h),e.linkProgram(d),!e.getProgramParameter(d,e.LINK_STATUS)){for(const t of[u,h])e.getShaderParameter(t,e.COMPILE_STATUS)||console.warn("[liquid-glass] shader failed to compile",e.getShaderInfoLog(t));return null}e.useProgram(d),e.bindBuffer(e.ARRAY_BUFFER,e.createBuffer()),e.bufferData(e.ARRAY_BUFFER,new Float32Array([-1,-1,3,-1,-1,3]),e.STATIC_DRAW);const b=e.getAttribLocation(d,"a");e.enableVertexAttribArray(b),e.vertexAttribPointer(b,2,e.FLOAT,!1,0,0);const v=()=>{const t=document.createElement("canvas");return{canvas:t,ctx:t.getContext("2d")}},L=t=>{e.texParameteri(e.TEXTURE_2D,e.TEXTURE_WRAP_S,e.CLAMP_TO_EDGE),e.texParameteri(e.TEXTURE_2D,e.TEXTURE_WRAP_T,e.CLAMP_TO_EDGE),e.texParameteri(e.TEXTURE_2D,e.TEXTURE_MAG_FILTER,e.LINEAR),e.texParameteri(e.TEXTURE_2D,e.TEXTURE_MIN_FILTER,t?e.LINEAR_MIPMAP_LINEAR:e.LINEAR)},M=t=>{const a=e.createTexture();return e.bindTexture(e.TEXTURE_2D,a),e.texImage2D(e.TEXTURE_2D,0,e.RGBA,1,1,0,e.RGBA,e.UNSIGNED_BYTE,new Uint8Array(4)),L(t),t&&e.generateMipmap(e.TEXTURE_2D),a},p=v(),g=(t,a,n,i)=>{const s=a.width,r=a.height;if(!t.tex||t.w!==s||t.h!==r?(t.tex&&e.deleteTexture(t.tex),t.tex=e.createTexture(),e.bindTexture(e.TEXTURE_2D,t.tex),L(n),e.texStorage2D(e.TEXTURE_2D,n?Math.floor(Math.log2(Math.max(s,r)))+1:1,e.RGBA8,s,r),t.w=s,t.h=r,i=null):e.bindTexture(e.TEXTURE_2D,t.tex),i&&p.ctx){const l=Math.min(s,Math.max(p.canvas.width,i.w)),f=Math.min(r,Math.max(p.canvas.height,i.h));(p.canvas.width!==l||p.canvas.height!==f)&&(p.canvas.width=l,p.canvas.height=f),i={x:Math.min(i.x,s-l),y:Math.min(i.y,r-f),w:l,h:f};const y=p.ctx;y.globalCompositeOperation="copy",y.imageSmoothingEnabled=!1,y.drawImage(a,i.x,i.y,i.w,i.h,0,0,i.w,i.h),e.texSubImage2D(e.TEXTURE_2D,0,i.x,r-i.y-i.h,e.RGBA,e.UNSIGNED_BYTE,p.canvas)}else i=null,e.texSubImage2D(e.TEXTURE_2D,0,0,0,e.RGBA,e.UNSIGNED_BYTE,a);return n&&e.generateMipmap(e.TEXTURE_2D),i??null},B=v(),F=v();if(!B.ctx||!F.ctx)return null;const z=12,U=new Map;let oe=0;const ne=(t,a)=>{const n=v();return n.canvas.width=t,n.canvas.height=a,n},T=(t,a,n,i)=>{const s=`${t}x${a}|${n}x${i}`;let r=U.get(s);if(!r){if(U.size>=z){let l="",f=1/0;for(const[m,E]of U)E.used<f&&([l,f]=[m,E.used]);const y=U.get(l);for(const m of y?[y.back,y.front]:[])m&&(m.canvas.width=m.canvas.height=0);U.delete(l)}U.set(s,r={back:ne(t,a),front:null,used:0})}return n&&!r.front&&(r.front=ne(n,i)),r.used=++oe,r},D={most:2},Me=(t,a)=>{const n=t.refraction;if(!n||t.blob?.material||O(n.blurMix??1)<1)return 0;const i=Math.max(0,n.blur??0)*Math.min(1,Math.max(.05,t.tune?.frostEdge??1))*a;return i>0?O(Math.floor(Math.log2(i*.8)-.5),0,D.most):0},R=new Map,K=v();if(!K.ctx)return null;const ve=[],ie=new Map,le=.5,tt=400,Ae=2e3;let X=!1,k=!1;const J={back:M(!0),front:M(!1)};e.activeTexture(e.TEXTURE3),e.bindTexture(e.TEXTURE_2D,J.front),e.activeTexture(e.TEXTURE0);const Q=120;e.pixelStorei(e.UNPACK_FLIP_Y_WEBGL,!0),e.pixelStorei(e.UNPACK_PREMULTIPLY_ALPHA_WEBGL,!0),e.uniform1i(e.getUniformLocation(d,"uBack"),0),e.uniform1i(e.getUniformLocation(d,"uFront"),1),e.uniform1i(e.getUniformLocation(d,"uAround"),2);const Be={area:15e4,sigma:5,texel:2.5,most:3};e.uniform1i(e.getUniformLocation(d,"uFrostPic"),3);const j=e.getUniformLocation(d,"uFrostPass");let H=0;const ae={tex:null,fbo:null,w:0,h:0,broken:!1},Nt=(t,a)=>{if(ae.broken)return!1;if(ae.tex&&ae.w>=t&&ae.h>=a)return!0;const n=Math.max(ae.w,t),i=Math.max(ae.h,a);return ae.tex&&e.deleteTexture(ae.tex),ae.tex=e.createTexture(),e.activeTexture(e.TEXTURE3),e.bindTexture(e.TEXTURE_2D,ae.tex),L(!1),e.texStorage2D(e.TEXTURE_2D,1,e.RGBA8,n,i),ae.fbo??=e.createFramebuffer(),e.bindFramebuffer(e.FRAMEBUFFER,ae.fbo),e.framebufferTexture2D(e.FRAMEBUFFER,e.COLOR_ATTACHMENT0,e.TEXTURE_2D,ae.tex,0),ae.broken=e.checkFramebufferStatus(e.FRAMEBUFFER)!==e.FRAMEBUFFER_COMPLETE,e.bindFramebuffer(e.FRAMEBUFFER,null),ae.w=n,ae.h=i,!ae.broken},_t=new Map,Tt=t=>(_t.has(t)||_t.set(t,e.getUniformLocation(d,t)),_t.get(t)??null),We=[],Xe=[],Pt=[],w=(t,a,n,i,s)=>{Xe.push(t),Pt.push(n===void 0?1:i===void 0?2:s===void 0?3:4),We.push(a,n??0,i??0,s??0)},to=new Map,ot=()=>{for(let t=0;t<Xe.length;t++){const a=t*4,n=We[a],i=We[a+1],s=We[a+2],r=We[a+3],l=to.get(Xe[t]);if(l&&l[0]===n&&l[1]===i&&l[2]===s&&l[3]===r)continue;l?[l[0],l[1],l[2],l[3]]=[n,i,s,r]:to.set(Xe[t],[n,i,s,r]);const f=Tt(Xe[t]);Pt[t]===1?e.uniform1f(f,n):Pt[t]===2?e.uniform2f(f,n,i):Pt[t]===3?e.uniform3f(f,n,i,s):e.uniform4f(f,n,i,s,r)}},bo=new WeakMap,je=new Set,zt=window.matchMedia("(prefers-reduced-motion: reduce)");let pt=!1;const Dt=document.createElement("canvas");Dt.width=Dt.height=1;const x=Dt.getContext("2d",{willReadFrequently:!0}),Gt=/^(?:#[0-9a-f]{3,8}|(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color)\([^()]*\)|black|white|transparent)$/i,qe=new Map,bt=t=>{if(!x)return[1,1,1,1];const a=Gt.test(t)&&!/currentcolor/i.test(t),n=a?qe.get(t):void 0;if(n)return[n[0],n[1],n[2],n[3]];const i=document.createElement("span");i.style.color=t,document.body.appendChild(i);const s=getComputedStyle(i).color;i.remove(),x.clearRect(0,0,1,1),x.fillStyle=s,x.fillRect(0,0,1,1);const[r,l,f,y]=x.getImageData(0,0,1,1).data;return a&&(qe.size>400&&qe.clear(),qe.set(t,[r/255,l/255,f/255,y/255])),[r/255,l/255,f/255,y/255]};let vt=!1;const Z={x:0,y:0,active:!1,moved:!1,mix:0},G={x:0,y:0,over:null,id:-1},Ve=new Map;let vo=!1;const De=t=>t.canvas.parentElement,oo=t=>!!t.blob&&Math.abs(G.x-(t.sx-t.bodyX+t.blob.x))<=t.blob.hx&&Math.abs(G.y-(t.sy+t.blob.y))<=t.blob.hy,ao=(t,a)=>{if((Math.abs(G.x-a.sx)>a.hx||Math.abs(G.y-a.sy)>a.hy)&&!oo(a))return!1;if(a.free)return!0;const n=De(t);return!!n&&G.over instanceof Node&&n.contains(G.over)&&!n.matches(':disabled, [data-disabled], [aria-disabled="true"]')},Ht=t=>{const a=De(t);for(const[n,i]of Ve){const s=De(n);if(n!==t&&!i.free&&n.visible&&a&&s&&s!==a&&a.contains(s)&&ao(n,i))return!1}return!0},Yt=(t,a,n)=>{const i=Ve.get(t);if(!i)return!1;const s=i.press||i.key,r=s?Mt.press:0;if(n){const l=i.glow.x!==r;return i.glow.x=r,i.glow.v=0,l}return wt(i.glow,r,s?{omega:2*Math.PI/Math.max(Mt.rise,.01),zeta:O(1-Mt.riseBounce,.05,1)}:{omega:2*Math.PI/Math.max(Mt.fade,.01),zeta:1},a)},Ot=":is([role=option],[role=menuitem],[data-glass-item],[data-glass-pick])",Ke=new Map,so=t=>{if(t<=0)return Co;if(t>=1)return jo;const a={...Co};for(const n of Object.keys(a))a[n]=Ye(Co[n],jo[n],t);return a},Je=(t,a,n,i,s,r=!1)=>{const l=De(t);if(!l)return null;let f=Ke.get(t);f||Ke.set(t,f={glow:{x:0,v:0},spread:{x:0,v:0},x:0,y:0,hold:0,level:0,small:0,height:0,by:-1,key:!1,choice:!1,halo:!1});const y=l.getBoundingClientRect();f.glow.x<.08&&(f.spread.x=f.spread.v=0),f.x=a===void 0?0:O(a-(y.left+y.width/2),-y.width/2,y.width/2),f.y=n===void 0?0:O(n-(y.top+y.height/2),-y.height/2,y.height/2),f.choice=!!i,f.halo=r,f.height=(i??s??l).offsetHeight,f.small=i?0:1-Et(2,2.4,(s??l).offsetWidth/Math.max(f.height,1));const m=so(f.small);return f.level=Math.min(Math.max(f.glow.x,0)+(i?m.select:1),m.stack),f.hold=m.hold,fe(),f},Rt=(t,a,n)=>{const i=Ke.get(t);if(!i)return!1;if(n){const m=i.glow.x!==0;return i.glow.x=i.glow.v=i.spread.x=i.spread.v=i.hold=0,m}const s=i.by!==-1||i.key||i.hold>0,r=i.hold>0;i.hold=Math.max(0,i.hold-a);const l=so(i.small),f=wt(i.glow,s?i.level:0,{omega:s?l.riseSpeed:l.fadeSpeed,zeta:1},a),y=wt(i.spread,s||i.glow.x>.004?1:0,{omega:l.spreadSpeed,zeta:1},a);return r||f||y&&i.glow.x>.004},yo=t=>{const a=Ke.get(t);if(!a||a.glow.x<=.004)return;const n=so(a.small),i=Math.max(.5,t.grow??1),s=O(a.spread.x),r=a.choice?n.selectReach+n.selectSpread*s:n.reach+n.spread*s;return{x:a.x/i,y:a.y/i,r:a.height*r,amount:Math.max(0,a.glow.x)*n.amount,blob:1,halo:a.halo?{around:"body",amount:n.halo}:void 0}},ht=new Map,Mo=t=>{let a=ht.get(t);return a||ht.set(t,a={x:{x:0,v:0},y:{x:0,v:0},by:null,driftX:0,driftY:0,own:null,moved:"",scaled:""}),a},So=(t,a)=>{const n=t.getBoundingClientRect();return{x:n.left+n.width/2-a.x.x,y:n.top+n.height/2-a.y.x}},no=(t,a)=>{a.by=null,t.held=!1},me=(t,a,n)=>{const i=ht.get(t);if(!i&&t.grow===void 0)return!1;const s=De(t);if(!s)return!1;const r=i??Mo(t);r.by&&t.pull!==!0&&no(t,r);let l=1,f=1,y=!1;if(n)r.x.x=r.x.v=r.y.x=r.y.v=r.driftX=r.driftY=0;else if(r.by||r.x.x!==0||r.y.x!==0||r.x.v!==0||r.y.v!==0||r.driftX!==0||r.driftY!==0){const Ce=Math.max(s.offsetWidth,1),Ee=Math.max(s.offsetHeight,1),$=Math.max(Ce,Ee),V=$<=xe.smallUntil;let ee=0,ze=0;const I=r.by;if(I){const Y=So(s,r),Pe=V?I.nowX-I.x-(Y.x-I.cx):I.nowX-O(I.nowX,Y.x-Ce/2,Y.x+Ce/2),_=V?I.nowY-I.y-(Y.y-I.cy):I.nowY-O(I.nowY,Y.y-Ee/2,Y.y+Ee/2),re=V?xe.smallReach+xe.smallReachPerPx*$:Math.min(xe.reachMax,xe.reach+xe.reachPerPx*$);ee=ia(Pe,re,xe.resistance),ze=ia(_,re,xe.resistance),a>0&&(r.driftX+=((Y.x-I.lastX)/a-r.driftX)*Math.min(1,a*xe.driftIn),r.driftY+=((Y.y-I.lastY)/a-r.driftY)*Math.min(1,a*xe.driftIn)),I.lastX=Y.x,I.lastY=Y.y}else r.driftX=Math.abs(r.driftX)<1?0:r.driftX*Math.exp(-a*xe.driftOut),r.driftY=Math.abs(r.driftY)<1?0:r.driftY*Math.exp(-a*xe.driftOut);const he=I?{omega:2*Math.PI/(xe.follow+xe.followPerPx*I.size),zeta:1}:{omega:2*Math.PI/xe.release,zeta:1-xe.releaseBounce},Ie=wt(r.x,ee,he,a),W=wt(r.y,ze,he,a),it=V?xe.smallStretchMax:xe.stretchMax,Te=(Y,Pe,_)=>Math.min(it,xe.stretch*Math.abs(Y.x)/Pe+xe.stretchPerSpeed*Math.abs(Y.v)+xe.stretchPerDrift*Math.abs(_)),se=Te(r.x,Ce,r.driftX),Le=Te(r.y,Ee,r.driftY);l=(1+se)/Math.sqrt(1+Le),f=(1+Le)/Math.sqrt(1+se),y=!!I||Ie||W||r.driftX!==0||r.driftY!==0}const m=Math.abs(r.x.x)>.01||Math.abs(r.y.x)>.01,E=`${r.x.x.toFixed(3)}px`,N=`${r.y.x.toFixed(3)}px`,C=m?r.own?`calc(${r.own[0]} + ${E}) calc(${r.own[1]??"0px"} + ${N})`:`${E} ${N}`:"",P=t.grow??1,A=Math.abs(l-1)<1e-4&&Math.abs(f-1)<1e-4,pe=A?P===1?"":P.toFixed(4):`${(P*l).toFixed(5)} ${(P*f).toFixed(5)}`;(C!==r.moved||pe!==r.scaled)&&(y=!0),C!==r.moved&&(s.style.translate=r.moved=C),pe!==r.scaled&&(s.style.scale=r.scaled=pe);const ce=t.pulled??(t.pulled={x:0,y:0,sx:1,sy:1});return ce.x=m?r.x.x:0,ce.y=m?r.y.x:0,ce.sx=A?1:l,ce.sy=A?1:f,y},ko=t=>{const a=Z.x-t.screenX,n=Z.y-t.screenY,i=Math.hypot(a,n),s=t.cursorLight?Z.mix:0;return{aim:s>0&&i>.5?Math.round(Math.atan2(n,a)*(360/Math.PI))*Math.PI/360:-Math.PI/2,mix:s}},Qe=(t,a)=>{const n=a.pointerLight!==!1?O(t.glow.x):0;if(n<=0)return null;const i=.2126*a.surface[0]+.7152*a.surface[1]+.0722*a.surface[2],s=t.onBlob&&t.blob?Math.max(t.blob.hx,t.blob.hy):Math.max(a.hx,a.hy),r=O(Mt.size*2*s,Mt.sizeMin,Math.max(Mt.sizeMin,Mt.sizeMax));return[t.x,t.y,r,n*O(Ye(Mt.strengthDark,Mt.strength,Et(.25,.6,i)))]},ro=4,Eo=Array.from({length:ro},(t,a)=>["uNear","uNearShape","uNearTint","uNearLine","uNearLook","uNearShade","uNearMirror","uNearGlow","uNearLight"].map(n=>`${n}[${a}]`)),io=Array.from({length:ro},(t,a)=>`uNearPair[${a}]`),Bt=Eo[0].length*4+2,lo=t=>t.refraction?t.strength*Math.max(0,t.tune?.mirror??1)*O((1-t.refraction.frost)/.4):0,at=t=>{const a=t.reflection?O(t.reflection.height*te.reach,te.reachMin,Math.max(te.reachMin,te.reachMax)):0;return{deep:Math.max(.01,te.depth)*Math.max(1,Math.min(t.hx,t.hy,a||1/0)),reach:lo(t)>0&&t.reflection?a:0,soft:Math.max(0,te.soft)*a}},gt=new Map;let co=new Set,jt=!1;const Ao=(t,a)=>{const n=De(t);if(!n||!a||a.width<2||a.height<2)return null;const i=a.scale&&a.scale>0?a.scale:1,s=Math.max(0,Math.min(a.radius,a.hx-.5,a.hy-.5)),r=a.refraction?(a.band??0)*a.unit:0;return{v:t,m:a,host:n,g:i,sx:a.screenX,sy:a.screenY,x:a.screenX+a.bodyX*i,y:a.screenY,hx:Math.max(a.hx,.5*a.unit)*i,hy:Math.max(a.hy,.5*a.unit)*i,r:s*i,fr:Math.min(Math.max(s,r),Math.max(0,Math.min(a.hx,a.hy)-.5))*i,rest:Ro*a.unit*i,du:a.unit*i}},q=(t,a,n,i,s)=>{const r=1/t.du,l=a.m,f=l.refraction,y=l.border?Math.max(0,l.borderWidth??1):0,m=l.border??l.color;s.push((a.x-t.sx)*r,(a.y-t.sy)*r,a.hx*r,a.hy*r),s.push(a.r*r,a.fr*r,Math.max(n*r,.001),Math.max(l.bevel,2)*a.du*r),s.push(l.color[0],l.color[1],l.color[2],f?O(f.frost):0),s.push(m[0],m[1],m[2],y>0?O(l.borderAlpha??1):0),s.push((f?.refract??0)*a.du*r,f?1:0,y*a.g*r,ko(l).aim),s.push(l.shadow*l.strength,l.shadowSoftness*a.du*r,l.shadowOffset*a.du*r,a.du*r);const E=at(l),N=lo(t.m);s.push(E.deep*a.g*r,E.reach*a.g*r,E.soft*a.g*r,N>0?lo(l)/N:0);const C=l.glow??yo(a.v);C?s.push((a.sx+C.x*a.g-t.sx)*r,(a.sy+C.y*a.g-t.sy)*r,C.r*a.g*r,Math.max(0,C.amount)):s.push(0,0,1,0);const P=Ve.get(a.v),A=P?Qe(P,l):null;A?s.push((a.sx+A[0]*a.g-t.sx)*r,(a.sy+A[1]*a.g-t.sy)*r,A[2]*a.g*r,A[3]):s.push(0,0,1,0),s.push(t.host.compareDocumentPosition(a.host)&Node.DOCUMENT_POSITION_FOLLOWING?1:0,i)},st=t=>{const a=[],n=new Set;for(const l of je){if(l.button!==!0||!l.visible)continue;n.add(l);let f=t.get(l);f===void 0&&t.set(l,f=l.lens(!1));const y=Ao(l,f);y&&a.push(y)}co=n;const i=new Set,s=new Set,r=new Set;for(const l of a){const f=[];for(const C of a){if(C===l||l.host.contains(C.host)||C.host.contains(l.host))continue;const P=ma(Math.min(l.rest,C.rest));if(P<=0)continue;const A=Math.max(Math.abs(C.x-l.x)-l.hx-C.hx,Math.abs(C.y-l.y)-l.hy-C.hy),pe=P*(1-Et(.5,1,A/P));pe>.05&&f.push({b:C,gap:A,k:pe,join:(1-Et(P/4,P/2,A))*O($t.light)})}f.sort((C,P)=>C.gap-P.gap);const y=[],m=[];for(const{b:C,k:P,join:A}of f.slice(0,ro))q(l,C,P,A,y),m.push(C.host);const E=gt.get(l.v);((E?.length??0)!==y.length||y.some((C,P)=>C!==E[P]))&&i.add(l.v),y.length?(gt.set(l.v,y),r.add(l.v)):gt.delete(l.v);const N=l.v.near??[];(N.length!==m.length||m.some(C=>!N.includes(C)))&&(l.v.near=m.length?m:void 0,s.add(l.v))}for(const l of[...gt.keys()])r.has(l)||(gt.delete(l),i.add(l));return{changed:i,regrouped:s}},Se={grain:32,most:.85},Fe=(t,a,n,i,s,r)=>{const l=a.refraction;if(!l?.part||r||(l.blur??0)>0||(l.radial??0)>0||l.bezel&&l.bezel.depth>0||l.magnify<=-1||a.blob||a.droplet&&a.droplet.r>0||a.droplets?.length||t.button===!0&&$t.on&&gt.get(t)?.length)return null;const f=a.unit,y=l.magnify>=0?1:1/(1+l.magnify),m=Math.max(a.hx,f/2)+2,E=Math.max(a.hy,f/2)+2,N=Math.abs(l.refract)*(1+.35*Math.abs(l.dispersion))*f,C=Math.max(l.blurCenter,l.blurEdge)+Math.log2(Math.max(f*n/2.27,.001)),P=2**(Math.ceil(Math.max(C,0))+2)+4,A=($,V,ee)=>{const ze=Math.max(0,Math.floor(O($*n,0,ee)-P)),I=Math.min(ee,Math.ceil(O(V*n,0,ee)+P)),he=Math.min(ee,Math.ceil((I-ze)/Se.grain)*Se.grain);return[Math.max(0,Math.min(ze,ee-he)),he]},[pe,ce]=A(a.cx+Math.min(0,y*(a.bodyX-m))-N,a.cx+Math.max(0,y*(a.bodyX+m))+N,i),[Ce,Ee]=A(a.cy-y*E-N,a.cy+y*E+N,s);return ce*Ee<Se.most*i*s?{x:pe,y:Ce,w:ce,h:Ee}:null},Ze=(t,a)=>!t||!!a&&t.x<=a.x&&t.y<=a.y&&t.x+t.w>=a.x+a.w&&t.y+t.h>=a.y+a.h,Ne={pad:3,most:.85},mt=(t,a,n,i,s,r)=>{if(s||r||t.blob||t.droplet&&t.droplet.r>0||t.droplets?.length)return null;const l=t.unit,f=Math.max(t.hx/l,.5),y=Math.max(t.hy/l,.5);let m=f,E=y,N=y;if(t.shadow*t.strength>0){const $=t.shadowSoftness,V=t.shadowOffset;if(!($>0)||!Number.isFinite(V))return null;m=f+1.5*$,E=y+Math.max(0,$-V,1.5*$-1.6*V),N=y+Math.max(0,$+V,1.5*$+1.6*V)}const C=l*a,P=(t.cx+t.bodyX)/l,A=t.cy/l,pe=Math.max(0,Math.floor((P-m)*C)-Ne.pad),ce=Math.min(n,Math.ceil((P+m)*C)+Ne.pad),Ce=Math.max(0,Math.floor((A-E)*C)-Ne.pad),Ee=Math.min(i,Math.ceil((A+N)*C)+Ne.pad);return ce>pe&&Ee>Ce&&(ce-pe)*(Ee-Ce)<Ne.most*n*i?{x:pe,y:Ce,w:ce-pe,h:Ee-Ce}:null},Ct=(t,a,n,i)=>{const s=i!==void 0?i:t.lens(a);let r=bo.get(t);if(r||bo.set(t,r={sent:[],box:""}),!s||s.width<2||s.height<2){t.ctx.clearRect(0,0,t.canvas.width,t.canvas.height),r.sent.length=0;return}const l=`${s.left}|${s.top}|${s.width}|${s.height}`;if(l!==r.box){r.box=l;const S=t.canvas.style;S.left=`${s.left}px`,S.top=`${s.top}px`,S.width=`${s.width}px`,S.height=`${s.height}px`}const f=Math.min(window.devicePixelRatio||1,2),y=Math.max(2,Math.round(s.width*f)),m=Math.max(2,Math.round(s.height*f));(t.canvas.width!==y||t.canvas.height!==m)&&(t.canvas.width=y,t.canvas.height=m,r.sent.length=0);const E=s.unit,N=s.refraction;let C=!0,P,A;const pe=!!N&&N.paint.length>1,ce=Me(s,f),Ce=N?.part?Fe(t,s,f,y,m,ce):null;if(N){P=R.get(t),P||R.set(t,P={back:{tex:null,w:0,h:0},front:{tex:null,w:0,h:0},w:0,h:0,skip:0,at:0,held:null});const S=performance.now(),de=P.w===y&&P.h===m&&P.skip===ce,Ge=Ze(P.held,Ce);if(C=!n&&de&&Ge&&S-P.at<Q,!C){const ct=ce?Math.max(2,Math.ceil(y/2**ce)):y,At=ce?Math.max(2,Math.ceil(m/2**ce)):m,He=T(ct,At,pe?y:0,pe?m:0);He.back.ctx.setTransform(1,0,0,1,0,0),He.back.ctx.clearRect(0,0,ct,At),ce?He.back.ctx.setTransform(ct/s.width,0,0,At/s.height,0,0):He.back.ctx.setTransform(f,0,0,f,0,0),pe&&He.front&&(He.front.ctx.setTransform(1,0,0,1,0,0),He.front.ctx.clearRect(0,0,y,m),He.front.ctx.setTransform(f,0,0,f,0,0)),C=N.paint(He.back.ctx,(He.front??F).ctx)===!1&&de&&Ge,C||(A=He,P.w=y,P.h=m,P.skip=ce,P.at=S)}}We.length=Xe.length=Pt.length=0;const Ee=N?O((1-N.frost)/.4):0,$=s.strength*Math.max(0,s.tune?.mirror??1)*Ee,V=$>.001?s.reflection:void 0;if(a&&s.reflection&&!V){const S=ie.get(t);S&&(S.due=!0)}let ee;if(V){let S=ie.get(t);S||ie.set(t,S={pic:{tex:null,w:0,h:0},w:0,h:0,at:0,left:0,top:0,reach:0,due:!0,timer:0,busy:!1});const de=S,Ge=O(V.height*te.reach,te.reachMin,Math.max(te.reachMin,te.reachMax)),ct=Math.max(2,Math.ceil((s.width+2*Ge)*le)),At=Math.max(2,Math.ceil((s.height+2*Ge)*le)),He=performance.now();if((a||V.live&&n||S.w!==ct||S.h!==At||S.reach!==Ge)&&(S.due=!0),S.due&&S.w&&X&&!V.live&&He-S.at<Ae)S.busy=!0;else if(S.due&&S.w&&He-S.at<tt)S.timer||(S.timer=window.setTimeout(()=>{de.timer=0,ie.get(t)===de&&(t.repaint=!0,fe())},tt-(He-S.at)));else if(S.due){S.due=!1,(K.canvas.width!==ct||K.canvas.height!==At)&&(K.canvas.width=ct,K.canvas.height=At);const Po=K.ctx;Po.setTransform(1,0,0,1,0,0),Po.clearRect(0,0,ct,At),Po.setTransform(le,0,0,le,Ge*le,Ge*le),V.paint(Po,Ge),ee=S,S.w=ct,S.h=At,S.at=He,S.left=s.left,S.top=s.top,S.reach=Ge,ve.push(S),C=!1}w("uAroundBox",(S.left-s.left-S.reach)/E,(S.top-s.top-S.reach)/E,S.w/le/E,S.h/le/E),w("uAroundScale",le*E),w("uReach",Ge/E)}else w("uAroundBox",0,0,1,1),w("uAroundScale",1),w("uReach",0);w("uTextured",N?1:0),w("uRefract",N?.refract??0),w("uMag",N?.magnify??0),w("uDisp",N?.dispersion??0),w("uBlurCenter",N?.blurCenter??0),w("uBlurEdge",N?.blurEdge??0),w("uBlurShift",Math.log2(Math.max(E*f/2.27,.001))),w("uFrost",N?.frost??0),w("uBackSkip",ce),w("uFrostBlur",Math.max(0,N?.blur??0)/E),w("uFrostMix",O(N?.blurMix??1));const ze=Math.max(0,N?.radial??0);w("uRadial",ze*window.innerWidth/E,ze*window.innerHeight/E);const I=N?.bezel&&N.bezel.depth>0?N.bezel:void 0;w("uBezel",I?I.depth/E:0,I?I.bend/E:0,I?O(I.zoom??1,.25,8):1,I?Math.max(0,I.split??0):0),w("uBezelShine",I?O(I.shine??0):0),w("uCssPx",1/E),w("uSize",y,m),w("uUnit",E*f),w("uDevicePx",1/(E*f)),w("uCenter",s.cx/E,s.cy/E),w("uHalf",Math.max(s.hx/E,.5),Math.max(s.hy/E,.5));const he=Math.max(0,Math.min(s.radius,s.hx-.5,s.hy-.5)/E);w("uRadius",he);const Ie=N?I?I.depth/E:s.band??0:0;w("uBand",Ie);const W=S=>Math.min(Math.max(S,Ie),Math.max(0,(Math.min(s.hx,s.hy)-.5)/E));w("uFieldRadius",W(he));const[it,Te,se,Le]=s.corners?s.corners.map(S=>Math.max(0,Math.min(S,s.hx-.5,s.hy-.5)/E)):[he,he,he,he];w("uCorners",it,Te,se,Le),w("uFieldCorners",W(it),W(Te),W(se),W(Le)),w("uBodyX",s.bodyX/E),w("uDrop",(s.droplet?.x??0)/E,(s.droplet?.r??0)/E,(s.droplet?.k??0)/E);const Y=s.droplets,Pe=Y?Math.min(la.length,Y.length):0;w("uDropCount",Pe);for(let S=0;S<Pe;S++)w(la[S],Y[S].x/E,Y[S].y/E,Y[S].r/E,Y[S].k/E);const _=s.blob;w("uBlob",(_?.x??0)/E,(_?.y??0)/E,(_?.hx??0)/E,(_?.hy??0)/E),w("uBlobShape",(_?.r??0)/E,(_?.k??0)/E),w("uBlobNeck",(_?.neck?.x??0)/E,(_?.neck?.w??0)/E),w("uBlobFade",_?.fade?.amount??0,_?.fade?.reach??.5);const re=_?.material;w("uBlobMat",O(re?.frost??0),Math.max(0,re?.blur??0)/E,Math.max(.05,re?.bendCurve??1.6),.35*Math.max(.05,re?.bendDepth??1)),w("uBlobLine",Math.max(0,re?.borderWidth??0)/E,O(re?.borderAlpha??0),re?1:0,O(re?.borderShade??1));const we=re?.color??s.color;w("uBlobLook",we[0],we[1],we[2],Math.max(0,re?.saturation??s.tune?.saturation??1)),w("uBevel",Math.max(s.bevel,2));const _e=s.tune??{};w("uRim",.55*s.strength*(_e.rim??1)),w("uCaustic",.08*s.strength*(_e.caustic??1)),w("uInner",.1*s.strength*(_e.inner??1)),w("uTopRefl",.3*s.strength*(_e.reflection??1)),w("uTopBase",.02*s.strength*(_e.reflection??1)),w("uRimWidth",Math.max(.05,_e.rimWidth??1)),w("uFresnel",.02*(_e.fresnel??1));const It=s.reflection?O(s.reflection.height*te.reach,te.reachMin,Math.max(te.reachMin,te.reachMax)):0,fo=Math.max(.01,te.depth)*Math.max(1,Math.min(s.hx,s.hy,It||1/0))/E;w("uMirror",O(te.line)*$,te.band*$,fo,O(te.dim)),w("uSoft",Math.max(0,te.soft)*It/E);const Ut=Math.max(te.near+te.mid+te.far,.001);w("uSeen",te.near/Ut,te.mid/Ut,te.far/Ut,Math.max(0,te.gain)),w("uBounce",Math.max(0,te.bounce),O(te.tint)*Ee),w("uFall",Math.max(.05,te.fall)),w("uUnder",Math.max(0,te.under),Math.max(te.under+.001,te.underFull)),w("uBendCurve",Math.max(.05,_e.bendCurve??1.6)),w("uEdgeBand",.35*Math.max(.05,_e.bendDepth??1)),w("uSaturation",Math.max(0,_e.saturation??1)),w("uFrostEdge",Math.max(.05,_e.frostEdge??1)),w("uShadow",s.shadow*s.strength),w("uShadowSoft",s.shadowSoftness),w("uShadowOffset",s.shadowOffset),w("uShadowFlush",s.shadowFlush?1:0),w("uSurface",...s.surface),w("uColor",...s.color),w("uEdgeClear",s.edgeClear),w("uBorder",...s.border??s.color);const po=s.outline&&s.outline.alpha>0?Math.max(0,s.outline.width):0;w("uBorderWidth",s.border?(Math.max(0,s.borderWidth??1)+po)/E:0),w("uOutline",...s.outline?.color??s.color,po?O(s.outline.alpha):0),w("uOutlineWidth",po/E),w("uBorderAlpha",O(s.borderAlpha??1));const{aim:Qt,mix:go}=ko(s);w("uLightDir",Math.cos(Qt),Math.sin(Qt)),w("uLightMix",go);const ft=s.glow??yo(t);w("uGlow",(ft?.x??0)/E,(ft?.y??0)/E,(ft?.r??0)/E,Math.max(0,ft?.amount??0)),w("uGlowHalo",ft?.halo?ft.halo.around==="blob"&&_?2:1:0,O(ft?.halo?.amount??0)),w("uGlowBlob",O(ft?.blob??1));let ue=Ve.get(t);const yt=s.lightOf&&s.lightOf!==t?Ve.get(s.lightOf):void 0;if(yt)ue={...yt,x:yt.x+yt.sx-yt.bodyX-s.screenX,y:yt.y+yt.sy-s.screenY};else if(s.pointerLight!==!1){if(!ue){const de=De(t);ue={glow:{x:0,v:0},x:0,y:0,press:!1,key:!1,free:!!de&&getComputedStyle(de).pointerEvents==="none",sx:0,sy:0,hx:0,hy:0,bodyX:0,blob:null,onBlob:!1},Ve.set(t,ue)}ue.sx=s.screenX+s.bodyX,ue.sy=s.screenY,ue.hx=s.hx,ue.hy=s.hy,ue.bodyX=s.bodyX,ue.blob=_?{x:_.x,y:_.y,hx:_.hx,hy:_.hy}:null;const S=ue.press||G.id!==-1&&ao(t,ue)&&Ht(t);S!==ue.press&&(vo=!0,S&&(ue.x=G.x-s.screenX,ue.y=G.y-s.screenY,ue.onBlob=oo(ue)&&(Math.abs(G.x-ue.sx)>ue.hx||Math.abs(G.y-ue.sy)>ue.hy))),ue.press=S}const Wt=ue?Qe(ue,s):null;Wt?w("uLight",Wt[0]/E,Wt[1]/E,Wt[2]/E,Wt[3]):w("uLight",0,0,1,0);const ge=t.button===!0&&$t.on?gt.get(t):void 0,Ue=ge?Math.min(ro,ge.length/Bt):0;w("uNearCount",Ue),Ue&&w("uNearFade",Math.max(.01,$t.lightFade));for(let S=0;S<Ue;S++){const de=Eo[S];for(let Ge=0;Ge<de.length;Ge++){const ct=S*Bt+Ge*4;w(de[Ge],ge[ct],ge[ct+1],ge[ct+2],ge[ct+3])}w(io[S],ge[S*Bt+Bt-2],ge[S*Bt+Bt-1])}if(C&&r.sent.length===We.length&&We.every((S,de)=>S===r.sent[de]))return;r.sent=We.slice(),(o.width<y||o.height<m)&&(o.width=Math.max(o.width,y),o.height=Math.max(o.height,m)),e.viewport(0,0,y,m),e.activeTexture(e.TEXTURE0),P&&A?P.held=g(P.back,A.back.canvas,!0,Ce):e.bindTexture(e.TEXTURE_2D,P?.back.tex??J.back),e.activeTexture(e.TEXTURE1),P&&A?.front&&pe?g(P.front,A.front.canvas,!1):e.bindTexture(e.TEXTURE_2D,pe&&P?.front.tex||J.front),e.activeTexture(e.TEXTURE2),ee?g(ee.pic,K.canvas,!0):e.bindTexture(e.TEXTURE_2D,V&&ie.get(t)?.pic.tex||J.back),ot();const Zt=N&&!_?.material?Math.max(0,N.blur??0)*Math.min(1,Math.max(.05,_e.frostEdge??1))*f:0,lt=Zt>=Be.sigma&&4*s.hx*s.hy*f*f>=Be.area?Math.min(Be.most,Math.floor(Zt/Be.texel)):0,No=lt>=2?Math.ceil(y/lt)+1:0,eo=lt>=2?Math.ceil(m/lt)+1:0;if(lt>=2&&Nt(No,eo)){const S=1/(lt*ae.w),de=1/(lt*ae.h);e.activeTexture(e.TEXTURE3),e.bindTexture(e.TEXTURE_2D,J.front),e.bindFramebuffer(e.FRAMEBUFFER,ae.fbo),e.invalidateFramebuffer(e.FRAMEBUFFER,[e.COLOR_ATTACHMENT0]),e.viewport(0,0,No,eo),e.uniform4f(j,1,lt,S,de),e.drawArrays(e.TRIANGLES,0,3),e.bindFramebuffer(e.FRAMEBUFFER,null),e.viewport(0,0,y,m),e.bindTexture(e.TEXTURE_2D,ae.tex),e.uniform4f(j,2,lt,S,de),H=2}else H&&(e.uniform4f(j,0,1,0,0),H=0);const Re=mt(s,f,y,m,Ue,!!ft?.halo);Re&&(e.enable(e.SCISSOR_TEST),e.scissor(Re.x,m-Re.y-Re.h,Re.w,Re.h)),e.drawArrays(e.TRIANGLES,0,3),t.ctx.clearRect(0,0,y,m),Re?(e.disable(e.SCISSOR_TEST),t.ctx.drawImage(o,Re.x,o.height-m+Re.y,Re.w,Re.h,Re.x,Re.y,Re.w,Re.h)):t.ctx.drawImage(o,0,o.height-m,y,m,0,0,y,m),t.drawn?.()},ut=new Set,dt=t=>{let a=!1;for(const n of[...ut])n(t)?a=!0:ut.delete(n);return a};let Lt=!1,et=0;const qt=t=>{const a=et?Math.min((t-et)/1e3,.03333333333333333):.016666666666666666;et=t,Lt=dt(a),Lt?requestAnimationFrame(qt):et=0},nt=()=>{Lt||!ut.size||(Lt=!0,requestAnimationFrame(qt))};let $e=0,xt=0;const rt=()=>document.documentElement.hasAttribute("data-youyu-resizing"),Oe=t=>{if($e=0,pt||rt()){xt=0;return}const a=xt?Math.min((t-xt)/1e3,1/30):1/60;xt=t;const n=zt.matches,i=Z.active&&!n?1:0,s=Z.mix;Z.mix+=(i-Z.mix)*Math.min(1,a*6),Math.abs(Z.mix-i)<.002&&(Z.mix=i);const r=Z.moved||Z.mix!==s;Z.moved=!1;let l=Z.mix!==i;X=k||l,dt(a)&&(l=X=!0);const f=[];let y=jt;jt=!1,vt=!1;for(const m of je){const E=m.step(a,n),N=me(m,a,n),C=E||N,P=Yt(m,a,n),A=Rt(m,a,n),pe=P||A;(C||pe)&&(l=X=!0);const ce=m.button===!0;if(ce&&m.visible!==co.has(m)&&(y=!0),!m.visible)continue;!n&&m.cursorLight!==!1&&(vt=!0);const Ce=m.repaint===!0;if(C||pe||m.dirty||Ce||r){const Ee=m.dirty;m.dirty=!1,m.repaint=!1,ce?f.push({v:m,refresh:Ee,repaint:C||Ee||Ce}):Ct(m,Ee,C||Ee||Ce)}}if(vt||(Z.active=!1,Z.mix=0),f.length||y){const m=new Map;for(const C of f)m.set(C.v,C.v.lens(C.refresh));const{changed:E,regrouped:N}=st(m);for(const C of f)Ct(C.v,C.refresh,C.repaint||N.has(C.v),m.get(C.v));for(const C of E)C.visible&&!f.some(P=>P.v===C)&&Ct(C,!1,N.has(C),m.get(C))}if(vo&&(l=!0),vo=!1,l)for(const m of ve)m.busy=!0;if(ve.length=0,k=l,l)fe();else{$e||(xt=0);let m=!1;for(const[E,N]of ie)N.busy&&(N.busy=!1,N.due=!0,N.at=0,E.repaint=!0,m=!0);m&&fe()}},fe=()=>{!$e&&!pt&&!rt()&&($e=requestAnimationFrame(Oe))},Vt=()=>{for(const t of je)t.dirty=!0;fe()};window.addEventListener("pointermove",t=>{!vt||t.pointerType!=="mouse"||(Z.x=t.clientX,Z.y=t.clientY,Z.active=!0,Z.moved=!0,fe())},{passive:!0}),document.documentElement.addEventListener("pointerleave",()=>{Z.active&&(Z.active=!1,Z.moved=!0,fe())}),window.addEventListener("pointerdown",t=>{if(t.button!==0||zt.matches||!(t.target instanceof Node)||$o.has(t))return;let a=null,n=null;for(const r of je){const l=De(r);if(!(r.pull!==!0||!l||!l.contains(t.target)||l.matches(':disabled, [data-disabled], [aria-disabled="true"]'))){if(ht.get(r)?.by)return;(!n||n.contains(l))&&(a=r,n=l)}}if(!a||!n)return;const i=Mo(a);if(!i.moved){const r=getComputedStyle(n).translate;i.own=!r||r==="none"?null:r.split(" ")}const s=So(n,i);i.by={id:t.pointerId,x:t.clientX,y:t.clientY,nowX:t.clientX,nowY:t.clientY,cx:s.x,cy:s.y,lastX:s.x,lastY:s.y,size:Math.max(n.offsetWidth,n.offsetHeight)},i.driftX=i.driftY=0,a.held=!0,fe()},{passive:!0,capture:!0}),window.addEventListener("pointermove",t=>{for(const a of ht.values())a.by?.id===t.pointerId&&(a.by.nowX=t.clientX,a.by.nowY=t.clientY,fe())},{passive:!0,capture:!0});const Fo=t=>{for(const[a,n]of ht)n.by?.id===t.pointerId&&(no(a,n),fe())};window.addEventListener("pointerup",Fo,{passive:!0,capture:!0}),window.addEventListener("pointercancel",Fo,{passive:!0,capture:!0});const Kt=()=>{Z.moved=!0,fe()};window.addEventListener("pointermove",t=>{t.pointerId===G.id&&(G.x=t.clientX,G.y=t.clientY,G.over=t.target,Kt())},{passive:!0,capture:!0}),window.addEventListener("pointerdown",t=>{t.button!==0||$o.has(t)||(G.x=t.clientX,G.y=t.clientY,G.over=t.target,G.id=t.pointerId,Kt())},{passive:!0,capture:!0});const ho=t=>{if(t.pointerId===G.id){G.id=-1;for(const a of Ve.values())a.press=!1;Kt()}};window.addEventListener("pointerup",ho,{passive:!0,capture:!0}),window.addEventListener("pointercancel",ho,{passive:!0,capture:!0}),window.addEventListener("pointerdown",t=>{if(t.button!==0||$o.has(t)||!(t.target instanceof Node))return;const a=t.target instanceof Element?t.target.closest(Ot):null,n=a&&!a.matches('[data-disabled], [aria-disabled="true"]')?a:null;let i=null,s=null;for(const l of je){const f=De(l);!f||f.matches(':disabled, [data-disabled], [aria-disabled="true"]')||(l.button===!0?!(l.pressArea??f).contains(t.target):!n||l.choices===!1||!l.visible||!f.contains(n))||(!s||s.contains(f))&&(i=l,s=f)}const r=i&&Je(i,t.clientX,t.clientY,i.button===!0?void 0:n??void 0);r&&(r.by=t.pointerId)},{passive:!0,capture:!0});const Jt=t=>{for(const a of Ke.values())a.by===t.pointerId&&(a.by=-1,fe())};window.addEventListener("pointerup",Jt,{passive:!0,capture:!0}),window.addEventListener("pointercancel",Jt,{passive:!0,capture:!0});const uo=t=>{if(t.key!==" "&&t.key!=="Enter")return;const a=t.type==="keydown";if(a&&t.repeat)return;if(!a){for(const f of Ke.values())f.key=!1;return fe()}const n=document.activeElement;if(!n)return;const i=n.closest(Ot),s=i&&!i.matches('[data-disabled], [aria-disabled="true"]')?i:null;let r=null,l=null;for(const f of je){const y=De(f);if(!(!y||y.matches(':disabled, [data-disabled], [aria-disabled="true"]')))if(f.button===!0){if(!n.contains(f.canvas))continue;const m=Je(f);m&&(m.key=!0)}else s&&f.choices!==!1&&f.visible&&y.contains(s)&&(!l||l.contains(y))&&(r=f,l=y)}if(r&&s){const f=s.getBoundingClientRect(),y=Je(r,f.left+f.width/2,f.top+f.height/2,s);y&&(y.key=!0)}fe()};window.addEventListener("keydown",uo,!0),window.addEventListener("keyup",uo,!0),window.addEventListener("focusout",()=>{for(const t of Ke.values())t.key=!1;fe()},!0);const ke=t=>{if(t.key!==" "&&t.key!=="Enter")return;const a=t.type==="keydown";if(a&&t.repeat)return;const n=document.activeElement;for(const[i,s]of Ve){const r=a&&!s.free&&!!n&&n.contains(i.canvas);r&&!s.key&&!s.press&&(s.x=s.bodyX,s.y=0),s.key=r}fe()};return window.addEventListener("keydown",ke,!0),window.addEventListener("keyup",ke,!0),window.addEventListener("focusout",()=>{for(const t of Ve.values())t.key=!1;fe()},!0),new MutationObserver(Vt).observe(document.documentElement,{attributes:!0,attributeFilter:["class","data-theme","style","data-youyu-resizing"]}),new MutationObserver(Vt).observe(document.body,{attributes:!0,attributeFilter:["data-theme"],subtree:!0}),window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change",Vt),window.addEventListener("resize",Vt,{passive:!0}),o.addEventListener("webglcontextlost",()=>{pt=!0;for(const t of je)t.lost(),t.ctx.clearRect(0,0,t.canvas.width,t.canvas.height);for(const[t,a]of ht){const n=De(t);t.held=!1,n&&a.moved&&(n.style.translate=""),n&&a.scaled&&(n.style.scale="")}ht.clear(),nt(),Io=void 0}),{add:t=>{je.add(t),jt=!0,fe()},remove:t=>{je.delete(t),vt&&t.cursorLight!==!1&&fe(),Ve.delete(t),Ke.delete(t),t.button===!0&&(jt=!0,fe()),gt.delete(t),co.delete(t),t.near=void 0;const a=ht.get(t);if(a){ht.delete(t),t.held=!1;const s=De(t);s&&a.moved&&(s.style.translate=""),s&&a.scaled&&(s.style.scale="")}const n=ie.get(t);n&&(ie.delete(t),clearTimeout(n.timer),e.deleteTexture(n.pic.tex));const i=R.get(t);i&&(R.delete(t),e.deleteTexture(i.back.tex),e.deleteTexture(i.front.tex))},wake:fe,light:(t,a)=>{t.button===!0||a?.press?Je(t,void 0,void 0,void 0,a?.on,a?.press===!0&&t.button!==!0):Je(t,void 0,void 0,a?.on??De(t)??void 0)},lit:t=>(Ke.get(t)?.glow.x??0)>.004||(Ve.get(t)?.glow.x??0)>.004,drive:t=>(ut.add(t),pt?nt():fe(),()=>{ut.delete(t)}),resolveColor:bt}}let Io;function xa(){return typeof window>"u"?null:(Io===void 0&&(Io=Wa()),Io)}const ca=1.08,Xa=1.04,ha=.08,$a=6,_a=.25,qo=new WeakMap,Va=o=>qo.get(o)?.(),ua=.16,da=.15,Oo={x:24,y:20},To={amount:.5,in:30,out:5,even:4,back:12},Uo={after:120,apart:50};let fa=0,wa=0;function Ga(o,e){const c=()=>{const u=Math.max(fa,wa+Uo.after)-performance.now();if(u>0)return o(window.setTimeout(c,u));fa=performance.now()+Uo.apart,o(0),e()};o(window.setTimeout(c,Uo.after))}const _o=24,Go=128,Ha=`
${Pa}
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
`;function Vo(o,e){if(Object.is(o,e))return!0;if(Array.isArray(o)&&Array.isArray(e))return o.length===e.length&&o.every((h,d)=>Vo(h,e[d]));if(!ye.isValidElement(o)||!ye.isValidElement(e)||o.type!==e.type||o.key!==e.key)return!1;const c=o.props,u=e.props;for(const h of new Set([...Object.keys(c),...Object.keys(u)])){const d=c[h],b=u[h];if(h==="children"){if(!Vo(d,b))return!1}else if((h==="icon"||(d===null||typeof d!="object")&&typeof d!="function"||(b===null||typeof b!="object")&&typeof b!="function")&&!Object.is(d,b)&&!(typeof d=="function"&&typeof b=="function"))return!1}return!0}function Ka(o){return ye.useSyncExternalStore(Fa,()=>Na(o),()=>o??"default")}function Ya({children:o}){const[e,c]=ye.useState({look:o,turn:0}),u=Array.isArray(o);if(!u&&!Vo(e.look,o)&&c({look:o,turn:e.turn+1}),u)return be.jsx(be.Fragment,{children:o.map((h,d)=>be.jsx(Ya,{children:h},d))});if(e.turn===0||o===null||o===void 0||typeof o=="boolean")return be.jsx(be.Fragment,{children:o});if(typeof o=="string"||typeof o=="number"){const h=String(o);return be.jsxs(be.Fragment,{children:[be.jsx("span",{"aria-hidden":!0,children:Array.from(h,(d,b)=>be.jsx("span",{"data-glass-letter":"",style:{"--glass-c":b},children:d},b))},e.turn),be.jsx("span",{className:"sr-only",children:h})]})}return be.jsx("span",{"data-glass-in":"",style:{display:"inline-flex"},children:o},e.turn)}const Ho="duration-[320ms] ease-[cubic-bezier(0.4,0,0.6,1)] motion-reduce:transition-none";function Ja({word:o,shown:e,keep:c=!1,children:u}){const h=ye.useRef(null),d=ye.useRef(null),[b,v]=ye.useState();if(ye.useLayoutEffect(()=>{const p=h.current,g=d.current;if(!p)return;const B=()=>{const z=parseFloat(getComputedStyle(p).width),U=g?parseFloat(getComputedStyle(g).width):0;z>0&&(U>0||!g)&&v(oe=>oe&&oe.word===z&&oe.icon===U?oe:{word:z,icon:U})};B();const F=new ResizeObserver(B);return F.observe(p),g&&F.observe(g),()=>F.disconnect()},[c]),c){const p=`max(var(--glass-open, 0), ${e?1:0})`;return be.jsxs("span",{className:"inline-flex items-center",children:[u,be.jsx("span",{"aria-hidden":!e,className:`block overflow-hidden transition-[width,opacity] ${Ho}`,style:b?{width:`calc(${b.word}px * ${p})`,opacity:p}:{maxWidth:`calc(999px * ${p})`,opacity:p},children:be.jsx("span",{ref:h,className:"block w-max ps-[var(--glass-gap,0.5em)] whitespace-nowrap",children:o})})]})}const L=b||e?"":"w-0",M=`col-start-1 row-start-1 transition-opacity ${Ho}`;return be.jsxs("span",{className:`relative grid items-center overflow-hidden transition-[width] ${Ho}`,style:{width:b&&(e?b.word:b.icon)},children:[be.jsx("span",{"aria-hidden":!e,className:`block ${M} ${L}`,style:{opacity:e?1:0},children:be.jsx("span",{ref:h,className:"block w-max whitespace-nowrap",children:o})}),be.jsx("span",{ref:d,"aria-hidden":e,className:`flex w-max items-center justify-self-start ${M}`,style:{opacity:e?0:1},children:u})]})}const Yo=new WeakSet;function Qa(o){const e=xa();if(!e||Yo.has(o))return;Yo.add(o);const c=new Map;let u=0;e.drive(h=>{let d=!1;const b=o.querySelectorAll("[data-glass-host]");for(const v of o.matches("[data-glass-host]")?[o,...b]:b){const L=v.getBoundingClientRect(),M=`${L.left.toFixed(2)}|${L.top.toFixed(2)}|${L.width.toFixed(2)}|${L.height.toFixed(2)}`;M!==c.get(v)&&(c.set(v,M),v.dispatchEvent(new Event("glass-measure")),d=!0)}return u=d?0:u+h,u<.25&&o.isConnected?!0:(Yo.delete(o),!1)})}function ja(){return be.jsx("style",{href:"liquid-glass",precedence:"default",children:Ha})}function Za({material:o="clear",droplet:e="none",tint:c=.6,blur:u=0,backdrop:h,live:d=!1,slack:b=0,except:v,trigger:L,disabled:M=!1,swell:p=!0,pulse:g,pulseHold:B,pull:F=!0,restHeight:z,optics:U}){const oe=ye.useRef(null),ne=ye.useRef(e),T=Math.max(0,typeof b=="number"?b:b.x??0),D=Math.max(0,typeof b=="number"?b:b.y??0),Me=typeof b=="object"&&!!b.fixedWidth,R=ye.useRef({tint:c,blur:u,optics:U,restHeight:z}),K=ye.useRef(null);ye.useEffect(()=>K.current?.(),[e,c,u,U,z]);const ve=ye.useRef(null),ie=ye.useRef(B);ye.useLayoutEffect(()=>{ne.current=e,R.current={tint:c,blur:u,optics:U,restHeight:z},ie.current=B},[e,c,u,U,z,B]);const le=ye.useRef(null),tt=ye.useRef(e);ye.useEffect(()=>{const X=tt.current;tt.current=e,X!==e&&X!=="none"&&e!=="none"&&le.current?.()},[e]);const Ae=ye.useRef(g);return ye.useEffect(()=>{Object.is(Ae.current,g)||(Ae.current=g,ve.current?.())},[g]),ye.useEffect(()=>{const X=oe.current,k=X?.parentElement,J=X?.getContext("2d"),Q=M?null:xa();if(!X||!k||!J||!Q)return;const Be=o==="clear";let j=0,H=0,ae=!1,Nt=null,_t=null,Tt=[1,1,1],We=[[1,1,1],[1,1,1]],Xe=null,Pt=1,w=null,to=!1,ot=1,bo=!1,je=!1,zt=!1,pt=!1,Dt=!1;const x={canvas:document.createElement("canvas"),ctx:null,key:"",at:0,stale:!0,fill:"",size:"",lx:0,ly:0,sx:0,sy:0,pinned:[],painted:[],pins:[],rigid:!1,ex:0,ey:0,a:1,d:1,e:0,f:0,box:{left:0,top:0,right:0,bottom:0},read:"",scrolled:!1,timer:0,near:void 0},Gt={x:0,v:0},qe={x:0,v:0},bt={x:0,v:0},vt={x:1,v:0},Z={x:0,v:0};let G=[];const Ve=[],vo=(q,st,Se,Fe)=>{const Ze=`${st.toFixed(1)}|${Se.toFixed(3)}|${Fe.toFixed(3)}`;if(Ve[q]===Ze)return;Ve[q]=Ze;const Ne=G[q].el.style;Ne.setProperty("--glass-drop-x",`${st.toFixed(1)}px`),Ne.setProperty("--glass-drop-size",Se.toFixed(3)),Ne.setProperty("--glass-drop-out",Fe.toFixed(3))};let De=0,oo=0;const ao=[];let Ht=0,Yt=0,Ot=0,Ke=!1;const so=()=>{Ke=!1,pt?(qe.v+=Oo.x,bt.v+=Oo.y):Ot=ua};let Je=0,Rt=0,yo="",ht="",Mo="";const So=q=>{yo!==q&&(yo=q,q?k.style.setProperty("--glass-bend",q):k.style.removeProperty("--glass-bend"))},no=()=>1+2*$a/Math.max(j,1),me={canvas:X,ctx:J,dirty:!0,visible:!1,button:p,get cursorLight(){return R.current.optics?.cursorLight!==!1},choices:R.current.optics?.pointerLight!==!1,pull:F&&p,grow:1,step:(q,st)=>{if(st){Gt.x=qe.x=bt.x=Gt.v=qe.v=bt.v=0,Z.x=ae&&ne.current==="apart"?1:0,Z.v=0;for(const rt of ao)rt.x=Z.x,rt.v=0;return Ht=Z.x?0:1,Rt=pt?1:0,Yt=Ot=Je=0,Ke=!1,So(""),vt.x=1,me.grow=1,ot!==1&&(me.dirty=!0),ot=1,!1}const Se=Yt>0;Yt=Math.max(0,Yt-q);const Fe=Ot>0;Ot=Math.max(0,Ot-q);const Ze=pt||Se||Fe?1:0,Ne=zt||p&&me.held===!0||Se,mt=Ne?Math.min(ca,no()):Ze?Math.min(Xa,no()):1,Ct=wt(Gt,Ne?1:0,St.press,q),ut=wt(qe,Ze,St.hoverX,q),dt=wt(bt,Ze,St.hoverY,q),Lt=wt(vt,mt,St.press,q),et=ne.current==="apart"&&me.visible&&!zt,qt=G.length>0;let nt=ae?wt(Z,et?1:0,qt?et?St.budBody:St.budIn:et?St.dropletOut:St.dropletIn,q):!1;oo=qt&&et?oo+q:0;for(let rt=0;rt<G.length;rt++){const Oe=et&&oo>=kt.wait+(rt?kt.lead+(rt-1)*kt.stagger:0);(wt(ao[rt]??={x:0,v:0},Oe?1:0,Oe?St.budOut:St.budIn,q)||et&&!Oe)&&(nt=!0)}Ht=O(Ht+(et?-1:1)*q*12),Ke&&(et||Z.x<da)&&so(),Je=O(Je+((Se?1:0)-Je)*Math.min(1,q*(Se?To.in:To.out))),!Se&&Je<.004&&(Je=0),Rt=O(Rt+(Ze-Rt)*Math.min(1,q*(Ze>Rt?To.even:To.back)));const $e=Je*To.amount*2*ha;So(Je?`${(1+$e*(qe.x-Rt)*H/Math.max(j,1)).toFixed(4)} ${(1+$e*(bt.x-Rt)).toFixed(4)}`:""),me.grow=vt.x;const xt=1-ot>.004;return ot=xt?ot+(1-ot)*Math.min(1,q*14):1,Ct||ut||dt||Lt||nt||Se||Fe||Ke||Je>0||xt||Be&&d&&me.visible},lens:q=>{if(q){j=k.offsetWidth,H=k.offsetHeight;const $=getComputedStyle(k),V=W=>W.endsWith("%")?Math.min(j,H)*parseFloat(W)/100:parseFloat(W)||0,ee=V($.borderTopLeftRadius);Nt=ee>=Math.min(j,H)/2-.5?null:ee;const ze=[ee,V($.borderTopRightRadius),V($.borderBottomRightRadius),V($.borderBottomLeftRadius)];_t=Nt!==null&&ze.some(W=>Math.abs(W-ee)>.01)?ze:null;const I=ae,he=ne.current==="none"?[]:[...k.children].filter(W=>W.hasAttribute("data-glass-drop"));ae=he.length>0,G=he.length>1?he.map(W=>({x:W.offsetLeft+k.clientLeft+W.offsetWidth/2-j/2,y:W.offsetTop+k.clientTop+W.offsetHeight/2-H/2,r:W.offsetWidth/2,el:W})).sort((W,it)=>W.x-it.x).slice(0,4):[],Ve.length=0,De=G.length?Math.max(0,j/2-(G[0].x-G[0].r-Math.max(0,G[1].x-G[1].r-G[0].x-G[0].r))):0,ae!==I&&Q.wake();const Ie=Q.resolveColor(Oa(k.parentElement));if(Tt=[Ie[0],Ie[1],Ie[2]],Be){const W=R.current.optics,it=.2126*Tt[0]+.7152*Tt[1]+.0722*Tt[2],Te=W?.tintColor||getComputedStyle(k).getPropertyValue("--glass-tint").trim()||(it>.5?"":W?.dark?.tintColor??""),se=Te?Q.resolveColor(Te):null,Le=se?[se[0],se[1],se[2]]:it>.5?[1,1,1]:[0,0,0],Y=.2126*Le[0]+.7152*Le[1]+.0722*Le[2]>.5?"light":"dark";k.dataset.glassTone!==Y&&(k.dataset.glassTone=Y),to=Y==="dark",We=[Le,Le];const Pe=to?{...W,...W?.dark}:W,_=Pe?.borderColor&&(Pe.borderAlpha??0)>0?Q.resolveColor(Pe.borderColor):null;Xe=_?[[_[0],_[1],_[2]],[_[0],_[1],_[2]]]:null,Pt=_?O((Pe?.borderAlpha??0)*_[3]):1;const re=(Pe?.outlineAlpha??0)>0?Q.resolveColor(Pe?.outlineColor||"#000000"):null;w=re?{color:[re[0],re[1],re[2]],alpha:O((Pe?.outlineAlpha??0)*re[3])}:null,ot=1,je=!0}else{const W="glassReady"in k.dataset,it=k.style.transition;k.style.transition="none",W&&delete k.dataset.glassReady;const Te=getComputedStyle(k),se=Q.resolveColor(Te.backgroundColor),Le=Te.borderTopStyle==="solid"&&parseFloat(Te.borderTopWidth)||0,Y=Q.resolveColor(Te.borderTopColor),Pe=Te.backgroundImage!=="none"||Te.borderTopStyle!=="solid"&&Te.borderTopStyle!=="none";W&&(k.dataset.glassReady="",getComputedStyle(k).backgroundColor),k.style.transition=it;const _=xo(Tt,[se[0],se[1],se[2]],se[3]),re=Le>0&&Y[3]>.02?xo(_,[Y[0],Y[1],Y[2]],Y[3]):null;bo=Pe||se[3]<.02&&!re;const we=je?xo(We[0],We[1],ot):_,_e=je&&Xe?xo(Xe[0],Xe[1],ot):re??_,It=je&&(we.some((fo,Ut)=>Math.abs(fo-_[Ut])>.004)||!!Xe!=!!re);We=[we,_],Xe=re?[_e,re]:null,ot=It?0:1,je=!0,It&&Q.wake()}}if(j<2||H<2)return null;if(bo)return Dt&&(Dt=!1,delete k.dataset.glassReady),null;const st=O(Gt.x,-.12,1.15),Se=Math.max(.5,vt.x),Fe=Ye(1,Math.min(ca,no()),st)/Se,Ze=H*ha/Se,Ne=G.length>0,mt=ae?O(Z.x,0,Ne?1.2:1.06):0,Ct=Ne?De*mt:H*(1+_a)*mt,ut=Math.max(1,R.current.restHeight??H),dt=H/2*Fe+Ze*bt.x,Lt=(j/2-H/2)*Fe+Ze*Ye(qe.x-bt.x,qe.x*.5,Et(0,.15,mt)),et=Ne?Math.ceil((G[G.length-1].x-(j/2-De))*kt.overshoot)+2:0,qt=Math.max(j/2*Fe+Ze*qe.x,!Ne&&mt>.001?Lt+dt:0),nt=me.pulled?.sx??1,$e=me.pulled?.sy??1,xt=nt===1&&$e===1?0:Math.max(j,H)<=xe.smallUntil?xe.smallStretchMax:xe.stretchMax,rt=p?Math.ceil(ma(H)/4)+3:0,Oe=R.current.optics,fe=(Oe?.shadow??1)>0,Vt=(p?34:34*.6)*Math.max(.05,Oe?.shadowSoftness??1)*1.5,Fo=((p?22:22*.5)*Math.max(0,Oe?.shadowOffset??1)*1.6+Vt)/Ro,Kt=fe&&(Oe?.shadowSoftness??1)>1?Math.ceil(ut*Vt/Ro)+8:0,ho=Oe?.bendMode!=="bezel"?0:Oe.bendDepth===void 0?Math.min(.3*Math.min(j,H),36):O(Oe.bendDepth)*Math.min(j,H)/2,Jt=ho>0?{depth:ho,bend:(Oe?.refraction??2)*.5*ho,zoom:Oe?.zoom,split:.2*Math.max(0,Oe?.dispersion??.6),shine:Oe?.rimShine}:void 0,uo=Jt&&Jt.bend<0?Math.ceil(-Jt.bend)+2:0,ke=Math.max(8,Math.ceil(qt*(1+xt)-j/2+2),rt,et,Kt,uo),t=Math.max(10,Math.ceil(dt*(1+xt)-H/2+2),rt,Math.ceil(Kt/3),uo),a=Math.max(fe?Math.round(ut*Math.max(.8,Fo+.08)+4)+(Kt?8:0):t,uo),n=t+(T>0||D>0?(_o-(Math.ceil(H)+t+a)%_o)%_o:0),i=T>0&&!Me?(Go-(Math.ceil(j)+2*ke)%Go)%Go:0,s=`${ke+j/2}px ${n+H/2}px`,r=nt===1&&$e===1?"":`${(1/nt).toFixed(6)} ${(1/$e).toFixed(6)}`;(r!==ht||r&&s!==Mo)&&(X.style.transformOrigin=Mo=s,X.style.scale=ht=r);const l=k.getBoundingClientRect(),f=O(Gt.x),y=ut/Ro,m=Ye(Ro*.42,62,f),E=Nt===null?999:Nt*(dt/(H/2)),N=_t?_t.map($=>$*(dt/(H/2))):void 0,{tint:C,blur:P,optics:A}=R.current,pe=Math.max(O(A?.light??1,0,3),1e-4),ce=H*.34*$e*Et(0,.15,mt)*(1-Et(.8,1,mt)),Ce=Math.hypot(dt*$e,Ct*Fe*nt/2)-dt*$e,Ee=Ne?G.flatMap(($,V)=>{const ee=Math.min(ao[V]?.x??0,1+kt.overshoot),ze=Ye(kt.seed,1,Et(0,Math.min(1,kt.grown+V*kt.grownStep),ee)),I=Ye(Ye(G[0].x,$.x,O(kt.from)),$.x,ee);if(vo(V,I-$.x,ze,O(ee)),ee<=.001)return[];const he=ut*kt.softness*Et(0,.15,ee)*(1-Et(.8,1,ee));return[{x:I,y:$.y,r:$.r*ze,k:he*(1-.6*Ht)}]}):void 0;return{left:-ke-k.clientLeft,top:-n-k.clientTop,width:j+2*ke+i,height:H+n+a,unit:y,cx:ke+j/2,cy:n+H/2,hx:((j/2-Ct/2)*Fe+Ze*qe.x)*nt,hy:dt*$e,radius:E,corners:N,bodyX:-Ct/2*Fe*nt,droplets:Ee,droplet:!Ne&&mt>.001?{x:Lt*nt,r:dt*$e,k:Ye(ce,Math.min(ce,4*Ce),Ht)}:void 0,bevel:(Nt===null?m:Math.min(m,E/y*1.2))*Math.max(.05,A?.bevel??1),band:Nt===null||ae?void 0:m*.35*Math.max(.05,A?.bendDepth??1),shadow:.12*Ye(.55,1,f)*Math.max(0,A?.shadow??1)/pe,shadowSoftness:34*Ye(.6,1,f)*Math.max(.05,A?.shadowSoftness??1),shadowOffset:22*Ye(.5,1,f)*Math.max(0,A?.shadowOffset??1),shadowFlush:A?.shadowFlush,strength:pe,tune:A&&{rim:A.rim,rimWidth:A.rimWidth,fresnel:A.fresnel,inner:A.inner,reflection:A.reflection,caustic:A.caustic,mirror:A.mirror,bendCurve:A.bendCurve,bendDepth:A.bendDepth,saturation:A.saturation,frostEdge:A.frostEdge},color:xo(We[0],We[1],ot),border:Xe?xo(Xe[0],Xe[1],ot):void 0,borderAlpha:Be?Pt:void 0,borderWidth:Be?A?.borderWidth:void 0,outline:Be&&w?{...w,width:Math.max(0,A?.outlineWidth??1)}:void 0,surface:Tt,edgeClear:.2,cursorLight:A?.cursorLight??!0,pointerLight:A?.pointerLight??!0,reflection:Be?{height:ut,live:d,paint:($,V)=>{const ee=k.getBoundingClientRect(),ze={left:ee.left+(ee.width-j)/2-ke,top:ee.top+(ee.height-H)/2-n,width:j+2*ke+i,height:H+n+a};La($,(h?k.closest(h):null)??document.body,ze,V,{skip:I=>I===k||I.hasAttribute("data-glass-skip")||!!v&&I.matches(v),onStale:Qe})}}:void 0,refraction:Be?{paint:$=>{$.translate(ke,n);const V=za(Tt),ee=V!==x.fill;x.fill=V,$.fillStyle=V,$.fillRect(-ke,-n,j+2*ke+i,H+n+a);const ze=(h?k.closest(h):null)??document.body,I=k.getBoundingClientRect(),he=I.left+(I.width-j)/2,Ie=I.top+(I.height-H)/2,W=$.canvas,it=`${W.width}:${W.height}:${Math.round(he*2)}:${Math.round(Ie*2)}:${Math.round(scrollX)}:${Math.round(scrollY)}`,Te=performance.now();x.ctx||(x.ctx=x.canvas.getContext("2d"));const se={left:he-ke,top:Ie-n,right:he+j+ke,bottom:Ie+H+a},Le=he-x.lx+scrollX-x.sx,Y=Ie-x.ly+scrollY-x.sy,Pe=x.pinned.filter(ge=>{const Ue=ge.getBoundingClientRect();return Ue.width>0&&Ue.height>0&&Ue.right>se.left&&Ue.left<se.right&&Ue.bottom>se.top&&Ue.top<se.bottom}),_=scrollX===x.sx&&scrollY===x.sy?Pe.every(ge=>x.painted.includes(ge)):x.rigid&&!Pe.length&&!x.pins.some(ge=>ge.right>Le-ke&&ge.left<Le+j+ke&&ge.bottom>Y-n&&ge.top<Y+H+a),re=!d&&_&&x.size===`${W.width}:${W.height}`&&Math.abs(Le)<.05&&Math.abs(Y)<.05,we=$.getTransform(),_e=it!==x.key,It=!d&&x.ex+x.ey>0&&_&&we.a===x.a&&we.d===x.d&&Le-ke>x.box.left-.05&&Y-n>x.box.top-.05&&Le+j+ke<x.box.right+.05&&Y+H+a<x.box.bottom+.05,fo=x.scrolled;x.scrolled=!1,x.near!==me.near&&(x.near=me.near,x.stale=!0);const Ut=Te-x.at>(d?12:120),po=re&&fo,Qt=!!x.ctx&&(x.stale||(It?ee:_e&&!re||Ut&&!po));if(clearTimeout(x.timer),x.timer=0,x.ctx&&Qt){x.stale=!1,x.key=it,x.at=Te,x.size=`${W.width}:${W.height}`,x.lx=he,x.ly=Ie,x.sx=scrollX,x.sy=scrollY;const ge=d?0:T,Ue=d?0:D,Zt=Math.round(ge*we.a),lt=Math.round(Ue*we.d);x.ex=Zt,x.ey=lt,x.a=we.a,x.d=we.d,x.e=we.e,x.f=we.f,x.box={left:-ke-ge,top:-n-Ue,right:j+ke+ge,bottom:H+a+Ue};const No={left:se.left-ge,top:se.top-Ue,right:se.right+ge,bottom:se.bottom+Ue};(x.canvas.width!==W.width+2*Zt||x.canvas.height!==W.height+2*lt)&&(x.canvas.width=W.width+2*Zt,x.canvas.height=W.height+2*lt);const eo=x.ctx;eo.setTransform(1,0,0,1,0,0),eo.clearRect(0,0,x.canvas.width,x.canvas.height),eo.setTransform(we.a,we.b,we.c,we.d,we.e+Zt,we.f+lt);const Re={pinned:[],touched:!1,loose:!1};ga(eo,ze,{origin:{left:he,top:Ie},region:No,pinnedIn:se,skip:S=>S===k||S.hasAttribute("data-glass-skip")||!!me.near?.includes(S)||!!v&&S.matches(v),onStale:()=>{x.stale=!0,me.dirty=!0,Q.wake()},found:Re}),x.pinned=Re.pinned,x.rigid=!Re.loose,x.painted=[],x.pins=[];for(const S of Re.touched?Re.pinned:[]){const de=S.getBoundingClientRect();de.width>0&&de.height>0&&de.right>se.left&&de.left<se.right&&de.bottom>se.top&&de.top<se.bottom&&(x.painted.push(S),x.pins.push({left:de.left-he,top:de.top-Ie,right:de.right-he,bottom:de.bottom-Ie}))}}$.save(),$.setTransform(1,0,0,1,0,0);const go=It&&!Qt,ft=go?-Math.round(x.ex+x.a*Le+x.e-we.e):-x.ex,ue=go?-Math.round(x.ey+x.d*Y+x.f-we.f):-x.ey;$.drawImage(x.canvas,ft,ue),$.restore(),(go?!re||!fo&&Te-x.at>Uo.after:po&&Ut&&!Qt)&&Ga(ge=>x.timer=ge,()=>{x.stale=!0,me.repaint=!0,Q.wake()});const yt=`${W.width}:${W.height}:${ft}:${ue}`,Wt=yt!==x.read;return x.read=yt,go&&Wt&&(wa=Te),Qt||ee||Wt},refract:Ye(44,37,f)*Math.max(0,A?.refraction??1),magnify:Math.max(0,A?.magnify??0),dispersion:Math.max(0,A?.dispersion??.12),blurCenter:Math.max(0,A?.clearBlur??.35),blurEdge:Math.max(0,A?.clearBlurEdge??2.2),frost:O(to?A?.dark?.tint??C:C),blur:P,blurMix:A?.frostMix,radial:A?.bendMode==="radial"?.065*Math.max(0,A?.refraction??1):void 0,bezel:Jt}:void 0,screenX:l.left+l.width/2,screenY:l.top+l.height/2,scale:l.width/Math.max(j*nt,.001)}},drawn:()=>{Dt||(Dt=!0,k.dataset.glassReady="")},lost:()=>{delete k.dataset.glassReady,me.grow=1}},ko=()=>k.matches(":disabled, [aria-disabled='true']"),Qe=()=>{me.dirty=!0,Q.wake()};K.current=Qe,le.current=()=>{!p||k.matches(":disabled")||(ae&&ne.current==="merged"&&Z.x>=da?Ke=!0:so(),Qe())},ve.current=()=>{!p||k.matches(":disabled")||(pt&&(qe.v+=Oo.x,bt.v+=Oo.y),Yt=Math.max(0,ie.current??ua),Q.light(me),Qe())},qo.set(k,()=>{Q.light(me),Qe()});const ro=()=>qo.delete(k),Eo=()=>{!p||ko()||(zt=!0,Q.wake())},io=()=>{zt=!1,Q.wake()},Bt=q=>{!p||q.pointerType!=="mouse"||ko()||(pt=!0,Qe())},lo=()=>{zt=!1,pt=!1,Qe()},at=(L?k.closest(L):null)??k;at!==k&&(me.pressArea=at),at.addEventListener("pointerdown",Eo),at.addEventListener("pointerup",io),at.addEventListener("pointercancel",io),at.addEventListener("pointerenter",Bt),at.addEventListener("pointerleave",lo);const gt=new IntersectionObserver(([q])=>{me.visible=q.isIntersecting,Qe()});gt.observe(k);const co=new ResizeObserver(Qe);co.observe(k),k.addEventListener("glass-measure",Qe);const jt=new MutationObserver(Qe);jt.observe(k,{childList:!0,attributes:!0,attributeFilter:["class","disabled","aria-pressed","aria-checked","aria-selected","aria-expanded","data-state"]});const Ao=q=>{const st=q.target instanceof Element?q.target:null;if(!st)x.scrolled=!0;else if(st.contains(k))x.stale=!0;else{const Se=st.getBoundingClientRect(),Fe=X.getBoundingClientRect();if(!(Se.right>Fe.left&&Se.left<Fe.right&&Se.bottom>Fe.top&&Se.top<Fe.bottom))return}me.repaint=!0,Q.wake()};return Be&&addEventListener("scroll",Ao,{passive:!0,capture:!0}),Q.add(me),()=>{Q.remove(me),clearTimeout(x.timer),J.clearRect(0,0,X.width,X.height),gt.disconnect(),co.disconnect(),k.removeEventListener("glass-measure",Qe),jt.disconnect(),removeEventListener("scroll",Ao,{capture:!0}),at.removeEventListener("pointerdown",Eo),at.removeEventListener("pointerup",io),at.removeEventListener("pointercancel",io),at.removeEventListener("pointerenter",Bt),at.removeEventListener("pointerleave",lo),delete k.dataset.glassReady,delete k.dataset.glassTone,k.style.removeProperty("--glass-bend");for(const q of G)for(const st of["--glass-drop-x","--glass-drop-size","--glass-drop-out"])q.el.style.removeProperty(st);X.style.scale="",K.current=null,ve.current=null,le.current=null,ro()}},[o,h,d,T,D,Me,v,L,M,p,F]),be.jsxs(be.Fragment,{children:[be.jsx(ja,{}),be.jsx("canvas",{ref:oe,"aria-hidden":!0,style:{position:"absolute",zIndex:-1,maxWidth:"none",pointerEvents:"none",width:0,height:0}})]})}export{Ha as GLASS_CSS,Ho as GLASS_REVEAL,Za as GlassLayer,Ja as GlassReveal,ja as GlassStyles,Ya as GlassSwap,Za as default,Qa as followGlass,Va as lightGlass,Ka as useGlassTempo,Ga as whenSettled};
