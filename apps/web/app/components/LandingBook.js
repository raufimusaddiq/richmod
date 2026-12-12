import { useEffect, useRef, useState } from "react";
import { CaretLeft, CaretRight } from "@phosphor-icons/react";
import { REDUCED_MOTION_QUERY } from "../lib/motion.js";

function grainTile(scene) {
  const tile = document.createElement("canvas");
  tile.width = 128;
  tile.height = 128;
  const g = tile.getContext("2d");
  const pixels = g.createImageData(128, 128);
  let seed = 20261212;
  const next = () => {
    seed = (seed * 1664525 + 1013904223) >>> 0;
    return seed / 4294967296;
  };
  for (let i = 0; i < pixels.data.length; i += 4) {
    const value = next() > .5 ? 255 : 0;
    pixels.data[i] = value;
    pixels.data[i + 1] = value;
    pixels.data[i + 2] = value;
    pixels.data[i + 3] = 14;
  }
  g.putImageData(pixels, 0, 0);
  const tex = new scene.CanvasTexture(tile);
  tex.wrapS = tex.wrapT = scene.RepeatWrapping;
  tex.repeat.set(6, 8);
  return tex;
}

function bookTexture(THREE, grain, type, background) {
  const canvas = document.createElement("canvas");
  canvas.width = 768;
  canvas.height = 1024;
  const g = canvas.getContext("2d");
  const cover = type === 0;
  g.fillStyle = background;
  g.fillRect(0, 0, 768, 1024);
  g.save();
  g.globalAlpha = cover ? .55 : .8;
  const pattern = grain?.image ? g.createPattern(grain.image, "repeat") : null;
  if (pattern) {
    g.fillStyle = pattern;
    g.fillRect(0, 0, 768, 1024);
  }
  g.restore();
  g.fillStyle = g.strokeStyle = cover ? "#e7c079" : "#231f18";
  if (cover) {
    g.lineWidth = 2;
    g.strokeRect(54, 54, 660, 916);
    g.font = "bold 76px Archivo, Arial";
    g.fillText("Richmod", 102, 190);
    g.font = "25px monospace";
    g.fillText("BUKU KELUARGA", 108, 245);
    g.fillText("2026", 105, 900);
    for (let i = 0; i < 34; i++) {
      g.beginPath();
      g.ellipse(353, 574, 222, 92, i * .09, 0, Math.PI * 2);
      g.stroke();
    }
  } else if (type > 1) {
    const [heading, value, lines] = [
      ["Pasar Santa", "Rp185.000", ["Buah|65.000", "Sayur|45.000", "Beras|75.000"]],
      ["Uang keluarga", "Rp4,88 juta", ["Pemasukan|18.500.000", "Tabungan|5.000.000", "Belanja|8.620.000"]],
      ["Tabungan", "Rp5 juta", ["Oktober|4.000.000", "November|4.500.000", "Desember|5.000.000"]],
      ["Belanja harian", "Rp406.667", ["Sisa uang|4.880.000", "Sisa hari|12", "Gajian|25 Desember"]],
    ][type - 2];
    g.fillStyle = "#362819";
    g.font = "46px Arial";
    g.fillText(heading, 68, 148);
    g.font = "bold 84px Arial";
    g.fillText(value, 65, 265);
    lines.forEach((line, i) => {
      const [k, v] = line.split("|");
      g.font = "38px Arial";
      g.fillText(k, 68, 408 + i * 89);
      g.fillText(v, 700 - g.measureText(v).width, 408 + i * 89);
    });
    for (let i = 0; i < 12; i++) {
      g.fillStyle = i < 9 ? "#ac7832" : "#ddccae";
      const h = type === 4 ? 65 + i * 14 : 200 - i * 12;
      g.fillRect(68 + 53 * i, 902 - h, 39, h);
    }
  } else {
    g.textAlign = "center";
    g.font = "bold 68px monospace";
    g.fillText("PASAR SANTA", 384, 125);
    g.font = "37px monospace";
    g.fillText("12 DES 2026   10:24", 384, 194);
    g.font = "46px monospace";
    ["----------------------", "Buah            65.000", "Sayur           45.000", "Beras           75.000", "----------------------", "TOTAL          185.000"].forEach((v, i) => g.fillText(v, 384, 291 + 75 * i));
    const widths = [3, 1, 4, 1, 2, 5, 1, 3, 2, 1, 4, 2, 1, 5, 3, 1, 2, 4, 1, 2, 3, 5, 1, 2, 4, 1, 3, 2, 5, 1, 2, 3, 1, 4, 2, 1, 3, 5, 2, 1, 4, 3, 1, 2, 5, 2, 1, 3, 4, 1, 2, 3, 1, 5, 2, 4, 1, 3, 2, 1, 4, 5, 1, 2, 3];
    let x = 115;
    widths.forEach((w, i) => {
      if (i % 2 === 0) g.fillRect(x, 790, w, 110);
      x += w + 3;
    });
  }
  const tex = new THREE.CanvasTexture(canvas);
  tex.colorSpace = THREE.SRGBColorSpace;
  tex.anisotropy = 8;
  return tex;
}

function buildScene(THREE, RoundedBoxGeometry) {
  const scene = new THREE.Scene();
  const group = new THREE.Group();
  scene.add(group);
  scene.add(new THREE.HemisphereLight(0xfff6e8, 0x736659, 1.65));
  for (const [x, y, z, p] of [[-5, 6, 7, 2.1], [6, 2, -4, 4], [1, -6, 3, .9]]) {
    const light = new THREE.DirectionalLight(0xffefcf, p);
    light.position.set(x, y, z);
    scene.add(light);
  }
  const mat = (color, metalness = 0, roughness = .48, map = null) => new THREE.MeshStandardMaterial({ color, metalness, roughness, map });
  const dark = mat(0x24221f);
  const gold = mat(0xd39b44, .73, .28);
  const cream = mat(0xe0ceb0);
  const mesh = (geo, material, x, y, z, parent = group) => {
    const obj = new THREE.Mesh(geo, material);
    parent.add(obj);
    obj.position.set(x, y, z);
    return obj;
  };
  const box = (w, h, d, x, y, z, material, r = .045) => mesh(new RoundedBoxGeometry(w, h, d, 4, r), material, x, y, z);
  const grain = grainTile(THREE);
  const print = (type, background) => mat(0xffffff, 0, .78, bookTexture(THREE, grain, type, background));
  box(3.22, 4.42, .43, -.23, 0, 0, cream);
  for (let i = 0; i < 13; i++) box(3.225, 4.425, .004, -.23, 0, -.19 + i * .031, mat(0xb5a385), .001);
  box(3.42, 4.6, .14, -.24, 0, -.27, dark);
  const hinge = new THREE.Group();
  const leaf = new THREE.Group();
  for (const pivot of [hinge, leaf]) {
    pivot.position.set(-1.88, 0, .25);
    group.add(pivot);
  }
  const cover = box(3.42, 4.6, .14, -.24, 0, .31, [dark, dark, dark, dark, mat(0xffffff, .18, .68, bookTexture(THREE, grain, 0, "#26241f")), print(2, "#faf2dd")]);
  hinge.attach(cover);
  box(3.22, 4.42, .01, -.23, 0, .221, [cream, cream, cream, cream, print(4, "#faf2dd"), cream], .003);
  const page = box(3.22, 4.42, .01, -.23, 0, .233, [cream, cream, cream, cream, print(3, "#faf2dd"), print(5, "#faf2dd")], .003);
  leaf.attach(page);
  box(.23, 4.59, .65, -1.88, 0, 0, dark, .11);
  hinge.attach(box(.14, 4.64, .035, 1.05, 0, .399, gold));
  box(.14, 4.64, .035, 1.05, 0, -.366, gold);
  box(.18, .53, .03, -.94, -2.38, .07, gold);
  const paper = mesh(new THREE.PlaneGeometry(1.95, 3.02, 40, 50), mat(0xffffff, 0, .84, bookTexture(THREE, grain, 1, "#faf2dd")), 1.45, -.3, .87);
  paper.material.side = THREE.DoubleSide;
  paper.rotation.z = -.39;
  const pos = paper.geometry.attributes.position;
  for (let i = 0; i < pos.count; i++) pos.setZ(i, .13 * Math.sin(pos.getY(i) * 3) + .07 * pos.getX(i) ** 2);
  paper.geometry.computeVertexNormals();
  function coin(x, y, z, r) {
    const coinGroup = new THREE.Group();
    group.add(coinGroup);
    coinGroup.position.set(x, y, z);
    coinGroup.rotation.set(.25, r, .15);
    mesh(new THREE.CylinderGeometry(.43, .43, .1, 80), gold, 0, 0, 0, coinGroup).rotation.x = Math.PI / 2;
    mesh(new THREE.TorusGeometry(.38, .016, 12, 64), gold, 0, 0, .055, coinGroup);
    for (let i = -1; i < 2; i++) mesh(new THREE.BoxGeometry(.068, .35, .026), gold, i * .113, 0, .06, coinGroup).rotation.z = -.21;
    return coinGroup;
  }
  const upper = coin(1.81, 1.94, .76, -.42);
  const lower = coin(-1.98, -1.68, 1.15, .84);
  return { scene, grain, group, hinge, leaf, paper, upper, lower };
}

export default function LandingBook({ sceneRef }) {
  const canvasRef = useRef(null);
  const stageRef = useRef(null);
  const turnRef = useRef(null);
  const startRef = useRef(null);
  const pendingTurnRef = useRef(0);
  const [bookReady, setBookReady] = useState(false);
  const [bookFailed, setBookFailed] = useState(false);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return undefined;
    let cancelled = false;
    let cleanup = null;
    let started = false;
    const reducedQuery = window.matchMedia(REDUCED_MOTION_QUERY);

    const begin = async () => {
      if (started || cancelled) return;
      started = true;
      let THREE;
      let RoundedBoxGeometry;
      try {
        await document.fonts?.ready;
        THREE = await import("three");
        ({ RoundedBoxGeometry } = await import("three/examples/jsm/geometries/RoundedBoxGeometry.js"));
      } catch {
        if (!cancelled) setBookFailed(true);
        return;
      }
      if (cancelled) return;
      let renderer;
      try {
        renderer = new THREE.WebGLRenderer({ canvas, antialias: true, alpha: true, powerPreference: "low-power", failIfMajorPerformanceCaveat: false });
      } catch {
        if (!cancelled) setBookFailed(true);
        return;
      }
      let failed = false;
      const fail = () => {
        if (failed || cancelled) return;
        failed = true;
        setBookFailed(true);
        setBookReady(false);
        cleanup?.();
      };
      const onContextLost = event => {
        event.preventDefault();
        fail();
      };
      const onContextCreationError = () => fail();
      canvas.addEventListener("webglcontextlost", onContextLost);
      canvas.addEventListener("webglcontextcreationerror", onContextCreationError);
      let built;
      try {
        built = buildScene(THREE, RoundedBoxGeometry);
      } catch {
        canvas.removeEventListener("webglcontextlost", onContextLost);
        canvas.removeEventListener("webglcontextcreationerror", onContextCreationError);
        renderer.dispose();
        renderer.forceContextLoss?.();
        if (!cancelled) setBookFailed(true);
        return;
      }
      const { scene, grain, group, hinge, leaf, paper, upper, lower } = built;
      const camera = new THREE.PerspectiveCamera(32, 1, .1, 80);
      camera.position.z = 12;
      let target = 0;
      let angle = 0;
      let start = null;
      let frame = 0;
      let progress = 0;
      let depth = 12;
      let dirty = true;
      let visible = true;
      let disposed = false;
      const smooth = (a, b) => THREE.MathUtils.smoothstep(progress, a, b);
      const render = () => {
        if (disposed) return;
        const lift = smooth(0, .235);
        const open = smooth(.25, .47);
        const turn = smooth(.5, .73);
        const close = smooth(.76, 1);
        const spin = Math.sin(progress * Math.PI * 2);
        group.rotation.set(.28 - .16 * lift + .18 * turn - .38 * close, angle - .43 + .76 * lift - .51 * open + .28 * turn + .45 * close, -.19 + .3 * lift - .2 * open + .15 * turn + .21 * close);
        group.position.x = -.98 * lift + 2.81 * open - 1.52 * close;
        hinge.rotation.y = -3.045 * open * (1 - close);
        leaf.rotation.y = -2.94 * turn * (1 - close);
        paper.position.set(1.45 - .78 * lift + 1.55 * open, -.3 + .36 * lift + 9 * open, .87 + 1.42 * lift + open);
        paper.rotation.set(-.1 * lift, -.31 * lift, -.39 + .36 * lift + .83 * open);
        paper.scale.setScalar(1 + .24 * lift);
        upper.position.set(1.81 + .72 * lift - 1.9 * open + .83 * close, 1.94 - .74 * spin, .76 + .75 * lift);
        lower.position.set(-1.98 + 1.26 * lift - 3.37 * open + 2.7 * close, -1.68 - .65 * lift + .8 * close, 1.15 + .26 * spin);
        upper.rotation.y = -.42 + progress * 10;
        lower.rotation.x = .25 + progress * 13;
        camera.position.z = depth * (1 - .09 * lift + .36 * open - .055 * turn - .27 * close);
        renderer.render(scene, camera);
      };
      const track = () => {
        const root = sceneRef.current;
        const beats = root ? [...root.querySelectorAll(".landing-beat")] : [];
        if (!beats.length || !root) return;
        const first = beats[0].getBoundingClientRect();
        const last = beats.at(-1).getBoundingClientRect();
        const span = last.top - first.top;
        progress = reducedQuery.matches || !span ? 0 : THREE.MathUtils.clamp((root.offsetTop - first.top) / span, 0, 1);
        dirty = true;
      };
      const schedule = () => {
        if (disposed || frame) return;
        frame = requestAnimationFrame(tick);
      };
      function tick() {
        frame = 0;
        if (disposed || !visible) return;
        if (dirty || Math.abs(target - angle) > .001) {
          angle += (target - angle) * .16;
          render();
          dirty = false;
          if (Math.abs(target - angle) > .001) schedule();
        }
      }
      const resize = () => {
        const w = canvas.clientWidth;
        const h = canvas.clientHeight;
        if (!w || !h) return;
        renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 1.75));
        renderer.setSize(w, h, false);
        camera.aspect = w / h;
        depth = 11.7 * Math.max(1, 1 / camera.aspect);
        camera.updateProjectionMatrix();
        track();
        render();
      };
      const observer = new ResizeObserver(resize);
      observer.observe(canvas);
      const move = value => {
        target = value;
        if (reducedQuery.matches) {
          angle = value;
          render();
        } else {
          schedule();
        }
      };
      turnRef.current = direction => move(target + direction * .65);
      const onPointerDown = event => {
        start = [event.clientX, target];
        if (canvas.setPointerCapture) {
          try { canvas.setPointerCapture(event.pointerId); } catch { start = null; }
        }
      };
      const onPointerMove = event => {
        if (start) move(start[1] + (event.clientX - start[0]) * .012);
      };
      const endPointer = () => { start = null; };
      canvas.addEventListener("pointerdown", onPointerDown);
      canvas.addEventListener("pointermove", onPointerMove);
      canvas.addEventListener("pointerup", endPointer);
      canvas.addEventListener("pointercancel", endPointer);
      const onKeyDown = event => {
        if (event.key === "ArrowLeft") { event.preventDefault(); turnRef.current?.(-1); }
        if (event.key === "ArrowRight") { event.preventDefault(); turnRef.current?.(1); }
      };
      canvas.addEventListener("keydown", onKeyDown);
      const visibility = new IntersectionObserver(entries => {
        visible = entries.some(entry => entry.isIntersecting);
        if (visible) { track(); schedule(); }
      });
      visibility.observe(canvas);
      const onReducedChange = () => { track(); render(); };
      const onScroll = () => { track(); if (!reducedQuery.matches) schedule(); };
      window.addEventListener("scroll", onScroll, { passive: true });
      reducedQuery.addEventListener?.("change", onReducedChange);
      cleanup = () => {
        if (disposed) return;
        disposed = true;
        if (frame) cancelAnimationFrame(frame);
        frame = 0;
        observer.disconnect();
        visibility.disconnect();
        window.removeEventListener("scroll", onScroll);
        reducedQuery.removeEventListener?.("change", onReducedChange);
        canvas.removeEventListener("pointerdown", onPointerDown);
        canvas.removeEventListener("pointermove", onPointerMove);
        canvas.removeEventListener("pointerup", endPointer);
        canvas.removeEventListener("pointercancel", endPointer);
        canvas.removeEventListener("keydown", onKeyDown);
        canvas.removeEventListener("webglcontextlost", onContextLost);
        canvas.removeEventListener("webglcontextcreationerror", onContextCreationError);
        turnRef.current = null;
        scene.traverse(obj => {
          obj.geometry?.dispose();
          if (obj.material) for (const material of [obj.material].flat()) {
            material.map?.dispose();
            material.dispose();
          }
        });
        grain.dispose();
        renderer.dispose();
        renderer.forceContextLoss?.();
      };
      try {
        resize();
      } catch {
        fail();
        return;
      }
      if (failed || cancelled) return;
      if (!cancelled) setBookReady(true);
      if (pendingTurnRef.current) {
        const pending = pendingTurnRef.current;
        pendingTurnRef.current = 0;
        turnRef.current?.(pending);
      }
      schedule();
    };

    const stage = stageRef.current;
    let idleTimer = 0;
    let stageObserver = null;
    if (reducedQuery.matches) {
      startRef.current = () => begin();
    } else {
      stageObserver = new IntersectionObserver(entries => {
        if (entries.some(entry => entry.isIntersecting)) {
          idleTimer = window.setTimeout(begin, 120);
          stageObserver?.disconnect();
        }
      }, { rootMargin: "200px" });
      if (stage) stageObserver.observe(stage);
      else begin();
    }
    const onReducedChange = () => {
      if (!reducedQuery.matches) begin();
    };
    reducedQuery.addEventListener?.("change", onReducedChange);
    return () => {
      cancelled = true;
      window.clearTimeout(idleTimer);
      stageObserver?.disconnect();
      reducedQuery.removeEventListener?.("change", onReducedChange);
      cleanup?.();
    };
  }, [sceneRef]);

  const turn = direction => {
    if (bookFailed) return;
    if (turnRef.current) {
      turnRef.current(direction);
      return;
    }
    pendingTurnRef.current += direction;
    startRef.current?.();
    if (turnRef.current) {
      const pending = pendingTurnRef.current;
      pendingTurnRef.current = 0;
      turnRef.current(pending);
    }
  };

  return <div className="landing-stage" data-landing-stage ref={stageRef}>
    {!bookReady && <img className="landing-book-fallback" src="/brand/landing-book.png" alt="" aria-hidden="true" />}
    <canvas ref={canvasRef} className={bookReady ? "is-ready" : undefined} tabIndex={bookReady && !bookFailed ? 0 : -1} role="img" aria-label="Buku kas keluarga Putra dan struk Pasar Santa" aria-describedby={!bookFailed ? "landing-book-controls-help" : undefined} aria-keyshortcuts="ArrowLeft ArrowRight" data-landing-book />
    {!bookFailed && <p id="landing-book-controls-help" className="visually-hidden">Kontrol buku: tekan panah kiri untuk memutar buku ke kiri, panah kanan untuk memutar ke kanan. Kamu juga bisa menyeret buku dengan tetikus atau sentuhan, atau memakai tombol Putar kiri dan Putar kanan di bawah.</p>}
    {!bookFailed && <div className="landing-turn">
      <button type="button" aria-label="Putar kiri" onClick={() => turn(-1)}><CaretLeft aria-hidden="true" /></button>
      <span aria-hidden="true">Putar buku</span>
      <button type="button" aria-label="Putar kanan" onClick={() => turn(1)}><CaretRight aria-hidden="true" /></button>
    </div>}
  </div>;
}
