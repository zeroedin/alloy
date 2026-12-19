// Forge smoke for the landing page hero.
//
// Look: fog in the site's blue, steel and cyan, lit warm from below, with a few sparks.
// Motion: a small 2D fluid solver. Velocity is carried along itself, kept
// incompressible, and given a little extra swirl; the smoke is a density field
// carried by that velocity. So smoke rises, curls, and parts around the pointer.
//
// It draws on <canvas id="hero-smoke"> inside .hero. Without WebGL float targets
// the canvas is hidden and the hero keeps its plain background. With
// prefers-reduced-motion it draws one still frame. The #smoke-toggle button pauses
// and plays it.
(function () {
  var canvas = document.getElementById('hero-smoke');
  if (!canvas) return;
  var hero = canvas.closest('.hero');
  var opts = { alpha: true, premultipliedAlpha: true, antialias: false, depth: false, stencil: false };
  var gl = canvas.getContext('webgl2', opts), v2 = !!gl;
  if (!gl) gl = canvas.getContext('webgl', opts);
  if (!gl) { canvas.hidden = true; return; }

  // Float render targets: the solver needs signed, precise values.
  var HALF, INTERNAL;
  if (v2) {
    if (!gl.getExtension('EXT_color_buffer_float') && !gl.getExtension('EXT_color_buffer_half_float')) { canvas.hidden = true; return; }
    HALF = gl.HALF_FLOAT; INTERNAL = gl.RGBA16F;
  } else {
    var hf = gl.getExtension('OES_texture_half_float');
    if (!hf || !gl.getExtension('OES_texture_half_float_linear')) { canvas.hidden = true; return; }
    gl.getExtension('EXT_color_buffer_half_float');
    HALF = hf.HALF_FLOAT_OES; INTERNAL = gl.RGBA;
  }

  var VS = 'attribute vec2 a;varying vec2 vUv;void main(){vUv=a*0.5+0.5;gl_Position=vec4(a,0.,1.);}';
  var HEAD = 'precision highp float;varying vec2 vUv;';
  var NOISE = [
    'float hash(vec2 p){return fract(sin(dot(p,vec2(127.1,311.7)))*43758.5453);}',
    'float vn(vec2 p){vec2 i=floor(p),f=fract(p);f=f*f*(3.0-2.0*f);',
    '  return mix(mix(hash(i),hash(i+vec2(1.,0.)),f.x),mix(hash(i+vec2(0.,1.)),hash(i+vec2(1.,1.)),f.x),f.y);}',
    'float fbm(vec2 p){float v=0.,a=.5;mat2 m=mat2(.8,.6,-.6,.8);for(int i=0;i<5;i++){v+=a*vn(p);p=m*p*2.0;a*=.5;}return v;}',
    'float fbm3(vec2 p){float v=0.,a=.5;mat2 m=mat2(.8,.6,-.6,.8);for(int i=0;i<3;i++){v+=a*vn(p);p=m*p*2.0;a*=.5;}return v;}',
    // where smoke is fed in: a band along the bottom, in patches that wander and flicker
    'float emit(vec2 uv,float t,float asp){float x=uv.x*asp;',
    '  float band=(1.0-smoothstep(0.0,0.15,uv.y));',
    '  float patch=smoothstep(0.42,0.72,fbm3(vec2(x*1.5,t*0.09)));',
    '  return band*patch*(0.55+0.45*fbm3(vec2(x*8.0,t*0.8)));}'
  ].join('\n');

  var F = {};
  F.advect = HEAD + 'uniform sampler2D uVel,uSrc;uniform vec2 texel;uniform float dt;uniform vec4 diss;' +
    'void main(){vec2 c=vUv-dt*texture2D(uVel,vUv).xy*texel;gl_FragColor=texture2D(uSrc,c)/(1.0+diss*dt);}';

  F.curl = HEAD + 'uniform sampler2D uVel;uniform vec2 texel;void main(){' +
    'float l=texture2D(uVel,vUv-vec2(texel.x,0.)).y,r=texture2D(uVel,vUv+vec2(texel.x,0.)).y;' +
    'float b=texture2D(uVel,vUv-vec2(0.,texel.y)).x,t=texture2D(uVel,vUv+vec2(0.,texel.y)).x;' +
    'gl_FragColor=vec4(0.5*((r-l)-(t-b)),0.,0.,1.);}';

  // extra swirl: push along the edges of existing eddies so they don't smear out
  F.swirl = HEAD + 'uniform sampler2D uVel,uCurl;uniform vec2 texel;uniform float dt,amount;void main(){' +
    'float l=abs(texture2D(uCurl,vUv-vec2(texel.x,0.)).x),r=abs(texture2D(uCurl,vUv+vec2(texel.x,0.)).x);' +
    'float b=abs(texture2D(uCurl,vUv-vec2(0.,texel.y)).x),t=abs(texture2D(uCurl,vUv+vec2(0.,texel.y)).x);' +
    'float w=texture2D(uCurl,vUv).x;vec2 n=0.5*vec2(r-l,t-b);n/=length(n)+1e-4;' +
    'vec2 v=texture2D(uVel,vUv).xy+dt*amount*w*vec2(n.y,-n.x);gl_FragColor=vec4(v,0.,1.);}';

  // everything that moves the air: heat rising, a gentle wandering draught, the pointer
  F.force = HEAD + NOISE + 'uniform sampler2D uVel,uDye;uniform vec2 texel,uPoint,uPV;uniform float dt,time,asp,uBuoy,uLift,uWind,uRadius;void main(){' +
    'vec2 v=texture2D(uVel,vUv).xy;vec4 d=texture2D(uDye,vUv);' +
    'v.y+=dt*(uBuoy*d.y+uLift*emit(vUv,time,asp));' +
    'vec2 q=vec2(vUv.x*asp,vUv.y)*2.2+vec2(0.,-time*0.03);float e=0.03;float tt=time*0.05;' +
    'float n1=fbm3(q+vec2(0.,e)+tt),n2=fbm3(q-vec2(0.,e)+tt),n3=fbm3(q+vec2(e,0.)+tt),n4=fbm3(q-vec2(e,0.)+tt);' +
    'v+=dt*uWind*vec2(n1-n2,n4-n3)/(2.0*e);' +
    // a hand through smoke drags the air with it: pull the air toward the pointer's own speed
    'vec2 p=vUv-uPoint;p.x*=asp;float w=exp(-dot(p,p)/uRadius)*smoothstep(0.5,12.0,length(uPV));' +
    'v=mix(v,uPV,clamp(w,0.,1.)*0.85);' +
    'float wall=smoothstep(0.0,2.0*texel.x,vUv.x)*(1.0-smoothstep(1.0-2.0*texel.x,1.0,vUv.x));v.x*=wall;' +
    'if(vUv.y<1.5*texel.y)v.y=max(v.y,0.);' +
    'gl_FragColor=vec4(v,0.,1.);}';

  F.div = HEAD + 'uniform sampler2D uVel;uniform vec2 texel;void main(){' +
    'float l=texture2D(uVel,vUv-vec2(texel.x,0.)).x,r=texture2D(uVel,vUv+vec2(texel.x,0.)).x;' +
    'float b=texture2D(uVel,vUv-vec2(0.,texel.y)).y,t=texture2D(uVel,vUv+vec2(0.,texel.y)).y;' +
    'gl_FragColor=vec4(0.5*(r-l+t-b),0.,0.,1.);}';

  F.fade = HEAD + 'uniform sampler2D uSrc;uniform float k;void main(){gl_FragColor=texture2D(uSrc,vUv)*k;}';

  F.press = HEAD + 'uniform sampler2D uP,uDiv;uniform vec2 texel;void main(){' +
    'float l=texture2D(uP,vUv-vec2(texel.x,0.)).x,r=texture2D(uP,vUv+vec2(texel.x,0.)).x;' +
    'float b=texture2D(uP,vUv-vec2(0.,texel.y)).x,t=texture2D(uP,vUv+vec2(0.,texel.y)).x;' +
    'gl_FragColor=vec4((l+r+b+t-texture2D(uDiv,vUv).x)*0.25,0.,0.,1.);}';

  F.grad = HEAD + 'uniform sampler2D uP,uVel;uniform vec2 texel;void main(){' +
    'float l=texture2D(uP,vUv-vec2(texel.x,0.)).x,r=texture2D(uP,vUv+vec2(texel.x,0.)).x;' +
    'float b=texture2D(uP,vUv-vec2(0.,texel.y)).x,t=texture2D(uP,vUv+vec2(0.,texel.y)).x;' +
    'gl_FragColor=vec4(texture2D(uVel,vUv).xy-vec2(r-l,t-b),0.,1.);}';

  // feed smoke in: thick and warm from the bottom, plus the thin fog the current hero has everywhere
  F.source = HEAD + NOISE + 'uniform sampler2D uDye;uniform float dt,time,asp,uRate,uHeat,uAmb,uFill;void main(){' +
    'vec4 d=texture2D(uDye,vUv);float e=emit(vUv,time,asp);d.x+=dt*uRate*e;d.y+=dt*uHeat*e;' +
    'vec2 q=vec2(vUv.x*asp,vUv.y);float t=time*0.04;' +
    'vec2 wp=q+vec2(fbm3(q*3.0+vec2(t*.5,t*.3)),fbm3(q*3.0+vec2(-t*.4,t*.6)+4.0))*0.3;' +
    'float fog=smoothstep(0.2,0.8,fbm(wp*2.0+t*0.15))*uAmb;' +
    'd.x+=dt*uFill*max(fog-d.x,0.);d.x=min(d.x,2.5);d.y=min(d.y,1.5);gl_FragColor=d;}';

  // sparks: each one is carried by the air, and also rises under its own heat
  F.sparks = HEAD + NOISE + 'uniform sampler2D uS,uVel;uniform vec2 texel;uniform float dt,time,asp,init;void main(){' +
    'vec4 s=texture2D(uS,vUv);float h1=hash(vUv*91.7+fract(time)*13.1),h2=hash(vUv*37.3+fract(time*1.3)*7.7+5.0),h3=hash(vUv*53.9+fract(time*0.7)*3.3+9.0);' +
    'if(init>0.5){gl_FragColor=vec4(h1,h2*0.5,h3,hash(vUv*11.3));return;}' +
    'vec2 v=texture2D(uVel,s.xy).xy*texel;' +
    's.xy+=dt*(v*0.9+vec2(sin(s.z*9.0+s.w*40.0)*0.012,0.025+0.035*s.w));' +
    's.z-=dt/(1.1+2.0*s.w);' +
    'if(s.z<=0.||s.y>1.03||s.x<-0.03||s.x>1.03){float x=h1;' +
    '  if(emit(vec2(x,0.02),time,asp)<0.12)x=fract(x+0.37+h2*0.2);' +   // prefer where smoke is being fed in
    '  s=vec4(x,-0.01+0.05*h2,1.0,h3);}' +
    'gl_FragColor=s;}';

  // draw: the current hero's fog colours and texture, with opacity from how much smoke is there
  F.draw = HEAD + NOISE + 'uniform sampler2D uDye,uVel;uniform vec2 texel;uniform float time,asp,uDens,uAlpha,uEmberMix,uGlow;uniform vec3 cBlue,cSteel,cCyan,cEmber;void main(){' +
    'vec4 d=texture2D(uDye,vUv);vec2 vel=texture2D(uVel,vUv).xy*texel;' +
    'vec2 q=vec2(vUv.x*asp,vUv.y)-vel*vec2(asp,1.)*0.35;float t=time*0.04;' +
    'float w1=fbm(q*3.0+vec2(t*.5,t*.3)),w2=fbm(q*3.0+vec2(-t*.4,t*.6)+4.0);vec2 wp=q+vec2(w1,w2)*0.3;' +
    'float f1=fbm(wp*2.5+vec2(t*.3,-t*.2)),f2=fbm(wp*3.0+vec2(-t*.5,t*.4)+8.0);' +
    'vec3 col=mix(cBlue,cSteel,smoothstep(0.3,0.7,f1));col=mix(col,cCyan,smoothstep(0.55,0.65,f2)*0.4);' +
    'float a=(1.0-exp(-d.x*uDens))*(0.62+0.76*f1);' +
    'float heat=clamp(d.y,0.,1.);col=mix(col,cEmber,heat*uEmberMix);' +
    'a=clamp(a*uAlpha,0.,1.);vec3 rgb=col*a+cEmber*heat*heat*uGlow*a;' +
    'float top=(1.0-smoothstep(0.86,1.0,vUv.y));gl_FragColor=vec4(rgb,a)*top;}';

  var SPARK_VS = 'attribute vec2 a;uniform sampler2D uS;uniform float size;varying float vL;' +
    'void main(){vec4 s=texture2D(uS,a);vL=sin(clamp(s.z,0.,1.)*3.14159)*(1.0-smoothstep(0.20,0.80,s.y));gl_Position=vec4(s.xy*2.0-1.0,0.,1.);gl_PointSize=size*(0.45+0.9*s.w)*(0.5+0.5*vL);}';
  var SPARK_FS = 'precision highp float;uniform vec3 color;uniform float amount;varying float vL;' +
    'void main(){float r=length(gl_PointCoord-0.5)*2.0;float core=(1.0-smoothstep(0.0,0.45,r));float halo=(1.0-smoothstep(0.0,1.0,r));float a=(core*0.55+halo*halo*0.30)*vL*amount;gl_FragColor=vec4(color*a,a*0.9);}';

  function sh(type, src) {
    var s = gl.createShader(type); gl.shaderSource(s, src); gl.compileShader(s);
    if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) console.warn('smoke shader:', gl.getShaderInfoLog(s));
    return s;
  }
  function program(vs, fs) {
    var p = gl.createProgram(); gl.attachShader(p, sh(gl.VERTEX_SHADER, vs)); gl.attachShader(p, sh(gl.FRAGMENT_SHADER, fs));
    gl.bindAttribLocation(p, 0, 'a'); gl.linkProgram(p);
    var u = {}, n = gl.getProgramParameter(p, gl.ACTIVE_UNIFORMS);
    for (var i = 0; i < n; i++) { var info = gl.getActiveUniform(p, i); u[info.name] = { loc: gl.getUniformLocation(p, info.name), type: info.type }; }
    return { p: p, u: u };
  }
  var P = {}; Object.keys(F).forEach(function (k) { P[k] = program(VS, F[k]); });
  var sparkP = program(SPARK_VS, SPARK_FS);

  function target(w, h, filter) {
    var tex = gl.createTexture(); gl.bindTexture(gl.TEXTURE_2D, tex);
    gl.texImage2D(gl.TEXTURE_2D, 0, INTERNAL, w, h, 0, gl.RGBA, HALF, null);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, filter); gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, filter);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE); gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
    var fb = gl.createFramebuffer(); gl.bindFramebuffer(gl.FRAMEBUFFER, fb);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, tex, 0);
    var ok = gl.checkFramebufferStatus(gl.FRAMEBUFFER) === gl.FRAMEBUFFER_COMPLETE;
    gl.viewport(0, 0, w, h); gl.clearColor(0, 0, 0, 0); gl.clear(gl.COLOR_BUFFER_BIT);
    return { tex: tex, fb: fb, w: w, h: h, ok: ok };
  }
  function pair(w, h, filter) { return { r: target(w, h, filter), w: target(w, h, filter), swap: function () { var t = this.r; this.r = this.w; this.w = t; } }; }

  var quad = gl.createBuffer();
  gl.bindBuffer(gl.ARRAY_BUFFER, quad);
  gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
  var SW = 6, SH = 3, ids = new Float32Array(SW * SH * 2);
  for (var j = 0; j < SH; j++) for (var i2 = 0; i2 < SW; i2++) { ids[(j * SW + i2) * 2] = (i2 + 0.5) / SW; ids[(j * SW + i2) * 2 + 1] = (j + 0.5) / SH; }
  var idBuf = gl.createBuffer(); gl.bindBuffer(gl.ARRAY_BUFFER, idBuf); gl.bufferData(gl.ARRAY_BUFFER, ids, gl.STATIC_DRAW);
  gl.enableVertexAttribArray(0);

  // run one pass: bind program, set uniforms (textures by name), draw into a target (or the screen)
  function run(prog, out, vals) {
    gl.useProgram(prog.p);
    var unit = 0;
    for (var k in vals) {
      var u = prog.u[k]; if (!u) continue; var v = vals[k];
      if (u.type === gl.SAMPLER_2D) { gl.activeTexture(gl.TEXTURE0 + unit); gl.bindTexture(gl.TEXTURE_2D, v.tex); gl.uniform1i(u.loc, unit++); }
      else if (typeof v === 'number') gl.uniform1f(u.loc, v);
      else if (v.length === 2) gl.uniform2fv(u.loc, v);
      else if (v.length === 3) gl.uniform3fv(u.loc, v);
      else gl.uniform4fv(u.loc, v);
    }
    gl.bindFramebuffer(gl.FRAMEBUFFER, out ? out.fb : null);
    gl.viewport(0, 0, out ? out.w : canvas.width, out ? out.h : canvas.height);
  }
  function fill() { gl.bindBuffer(gl.ARRAY_BUFFER, quad); gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0); gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4); }

  var vel, dye, prs, div, curl, sparks, sim = [0, 0], asp = 2, ready = false;
  var simTime = 100, warm = 0, pointer = { x: 0.5, y: 0.5, vx: 0, vy: 0 };

  function step(dt) {
    var tx = [1 / sim[0], 1 / sim[1]];
    gl.disable(gl.BLEND);
    simTime += dt;
    run(P.curl, curl, { uVel: vel.r, texel: tx }); fill();
    run(P.swirl, vel.w, { uVel: vel.r, uCurl: curl, texel: tx, dt: dt, amount: 6 }); fill(); vel.swap();
    run(P.force, vel.w, { uVel: vel.r, uDye: dye.r, texel: tx, uPoint: [pointer.x, pointer.y], uPV: [pointer.vx, pointer.vy], dt: dt, time: simTime, asp: asp, uBuoy: 26, uLift: 9, uWind: 2.6, uRadius: 0.0045 }); fill(); vel.swap();
    run(P.div, div, { uVel: vel.r, texel: tx }); fill();
    run(P.fade, prs.w, { uSrc: prs.r, k: 0.8 }); fill(); prs.swap();
    for (var i = 0; i < 18; i++) { run(P.press, prs.w, { uP: prs.r, uDiv: div, texel: tx }); fill(); prs.swap(); }
    run(P.grad, vel.w, { uP: prs.r, uVel: vel.r, texel: tx }); fill(); vel.swap();
    run(P.advect, vel.w, { uVel: vel.r, uSrc: vel.r, texel: tx, dt: dt, diss: [0.45, 0.45, 0, 0] }); fill(); vel.swap();
    run(P.advect, dye.w, { uVel: vel.r, uSrc: dye.r, texel: tx, dt: dt, diss: [0.30, 3.2, 0, 0] }); fill(); dye.swap();
    run(P.source, dye.w, { uDye: dye.r, dt: dt, time: simTime, asp: asp, uRate: 1.15, uHeat: 3.0, uAmb: 0.26, uFill: 0.40 }); fill(); dye.swap();
    run(P.sparks, sparks.w, { uS: sparks.r, uVel: vel.r, texel: tx, dt: dt, time: simTime, asp: asp, init: 0 }); fill(); sparks.swap();
  }

  function build() {
    var cw = Math.max(canvas.clientWidth, 2), ch = Math.max(canvas.clientHeight, 2);
    asp = cw / ch;
    var scale = Math.min(0.75, 1200 / cw);
    canvas.width = Math.round(cw * scale); canvas.height = Math.round(ch * scale);
    var sw = asp >= 1 ? 176 : Math.round(176 * asp), shh = asp >= 1 ? Math.round(176 / asp) : 176;
    if (ready && sim[0] === sw && sim[1] === shh) return;
    sim = [sw, shh];
    vel = pair(sw, shh, gl.LINEAR); prs = pair(sw, shh, gl.NEAREST);
    div = target(sw, shh, gl.NEAREST); curl = target(sw, shh, gl.NEAREST);
    dye = pair(sw * 3, shh * 3, gl.LINEAR);
    sparks = pair(SW, SH, gl.NEAREST);
    if (!vel.r.ok) { canvas.hidden = true; ready = false; return; }
    simTime = 100; gl.disable(gl.BLEND);
    run(P.sparks, sparks.w, { uS: sparks.r, uVel: vel.r, texel: [1 / sw, 1 / shh], dt: 0, time: simTime, asp: asp, init: 1 }); fill(); sparks.swap();
    ready = true;
    // Start with smoke already risen, not an empty hero: run the solver ahead, a few
    // steps per frame so the page stays responsive, and keep the canvas clear until done.
    warm = 260;
    canvas.style.opacity = '0';
  }

  var LOOK = {
    dark:  { cBlue: [0.376, 0.647, 0.980], cSteel: [0.44, 0.50, 0.56], cCyan: [0.369, 0.720, 0.876], cEmber: [1.0, 0.52, 0.20], uAlpha: 0.29, uEmberMix: 0.55, uGlow: 0.50, spark: [1.0, 0.72, 0.36], sparkAmount: 0.75 },
    light: { cBlue: [0.30, 0.43, 0.68], cSteel: [0.42, 0.47, 0.54], cCyan: [0.33, 0.55, 0.70], cEmber: [0.95, 0.47, 0.16], uAlpha: 0.36, uEmberMix: 0.45, uGlow: 0.22, spark: [0.56, 0.21, 0.05], sparkAmount: 0.8 }
  };
  function dark() {
    var t = document.documentElement.getAttribute('data-theme');
    if (t === 'dark' || t === 'light') return t === 'dark';
    return window.matchMedia('(prefers-color-scheme: dark)').matches;
  }
  function draw() {
    var L = dark() ? LOOK.dark : LOOK.light;
    gl.disable(gl.BLEND);
    run(P.draw, null, { uDye: dye.r, uVel: vel.r, texel: [1 / sim[0], 1 / sim[1]], time: simTime, asp: asp, uDens: 1.5, uAlpha: L.uAlpha, uEmberMix: L.uEmberMix, uGlow: L.uGlow, cBlue: L.cBlue, cSteel: L.cSteel, cCyan: L.cCyan, cEmber: L.cEmber });
    gl.clearColor(0, 0, 0, 0); gl.clear(gl.COLOR_BUFFER_BIT); fill();
    gl.enable(gl.BLEND); gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA);
    run(sparkP, null, { uS: sparks.r, size: Math.max(5, canvas.height / 62), color: L.spark, amount: L.sparkAmount });
    gl.bindBuffer(gl.ARRAY_BUFFER, idBuf); gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0); gl.drawArrays(gl.POINTS, 0, SW * SH);
  }

  // pointer: position in the hero, speed in solver cells per second
  var last = null;
  hero.addEventListener('pointermove', function (e) {
    var r = hero.getBoundingClientRect(), x = (e.clientX - r.left) / r.width, y = 1 - (e.clientY - r.top) / r.height, now = performance.now();
    if (last) {
      var dtp = Math.max((now - last.t) / 1000, 1 / 240);
      var vx = (x - last.x) * sim[0] / dtp, vy = (y - last.y) * sim[1] / dtp, m = Math.hypot(vx, vy), cap = 170;
      if (m > cap) { vx *= cap / m; vy *= cap / m; }
      pointer.vx += (vx - pointer.vx) * 0.6; pointer.vy += (vy - pointer.vy) * 0.6;
    }
    pointer.x = x; pointer.y = y; last = { x: x, y: y, t: now };
  });
  hero.addEventListener('pointerleave', function () { last = null; });

  var still = window.matchMedia('(prefers-reduced-motion: reduce)');
  var raf = 0, visible = true, prev = 0;

  // Pause and play (WCAG 2.2.2). The choice is remembered for the next visit.
  var toggle = document.getElementById('smoke-toggle'), paused = false;
  try { paused = window.localStorage.getItem('alloy-smoke') === 'paused'; } catch (e) { /* storage is off: start playing */ }
  function syncToggle() {
    if (!toggle) return;
    toggle.hidden = !ready || still.matches;   // nothing to pause when nothing moves
    toggle.setAttribute('aria-pressed', paused ? 'true' : 'false');
  }
  if (toggle) toggle.addEventListener('click', function () {
    paused = !paused;
    try { window.localStorage.setItem('alloy-smoke', paused ? 'paused' : 'playing'); } catch (e) { /* not remembered */ }
    syncToggle(); kick();
  });
  function frame(ts) {
    raf = 0;
    if (!ready) return;
    if (warm > 0) {
      var n = Math.min(warm, 16);
      for (var i = 0; i < n; i++) step(1 / 30);
      warm -= n;
      if (warm > 0) { raf = requestAnimationFrame(frame); return; }
      canvas.style.opacity = '';
      prev = 0;
    }
    var dt = prev ? Math.min((ts - prev) / 1000, 1 / 30) : 1 / 60; prev = ts;
    var moving = !still.matches && !paused;
    if (moving) {
      step(dt);
      pointer.vx *= 0.82; pointer.vy *= 0.82;   // the push fades once the pointer stops
    }
    draw();
    syncToggle();
    if (moving && visible) raf = requestAnimationFrame(frame);
  }
  function kick() { prev = 0; if (!raf) raf = requestAnimationFrame(frame); }
  new ResizeObserver(function () { build(); kick(); }).observe(canvas);
  build();
  new IntersectionObserver(function (es) { visible = es[0].isIntersecting; if (visible) kick(); }).observe(canvas);
  still.addEventListener('change', function () { syncToggle(); kick(); });
  window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', kick);
  new MutationObserver(kick).observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
  kick();
})();
