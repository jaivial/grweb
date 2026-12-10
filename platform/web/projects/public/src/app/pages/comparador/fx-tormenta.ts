import { isPlatformBrowser } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, ElementRef, PLATFORM_ID, afterNextRender, effect, inject, input, untracked, viewChild } from '@angular/core';
import type * as THREE from 'three';

/**
 * FX / Tormenta (Figma «Sistema · Componentes · v7 FX»): black clouds coming in from both sides, a red lightning bolt
 * behind them (only its glow and a few segments peek between the masses) and low smoke. Three.js, loaded on demand in
 * the browser; fixed layer behind the page, pointer-events none, aria-hidden. With prefers-reduced-motion, without
 * WebGL or during SSR only the static gradient (the Figma frame) is painted. Fills its parent (the page pins it to the
 * viewport) and stops rendering while the tab is hidden or the layer is out of view. `relampago`: bump it to strike now
 * (a new rival was chosen).
 */
@Component({
  selector: 'gr-fx-tormenta',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'pointer-events-none absolute inset-0 overflow-hidden' },
  template: `
    <div class="absolute inset-0 bg-[radial-gradient(60%_45%_at_50%_28%,rgb(110_20_32/0.45),transparent_70%),linear-gradient(90deg,#050404_0%,transparent_22%,transparent_78%,#050404_100%)]"></div>
    <canvas #lienzo class="absolute inset-0 size-full"></canvas>
    <div class="absolute inset-0 bg-[radial-gradient(ellipse_at_center,transparent_55%,rgb(14_12_13/0.85)_100%)]"></div>
  `,
})
export class FxTormenta {
  readonly relampago = input(0);
  private readonly lienzo = viewChild.required<ElementRef<HTMLCanvasElement>>('lienzo');
  private golpe: (() => void) | null = null;

  constructor() {
    const browser = isPlatformBrowser(inject(PLATFORM_ID));
    const destroy = inject(DestroyRef);
    effect(() => {
      if (this.relampago() > 0) untracked(() => this.golpe?.());
    });
    if (!browser) return;
    afterNextRender(() => {
      if (matchMedia('(prefers-reduced-motion: reduce)').matches) return;
      let parar = () => {};
      let vivo = true;
      destroy.onDestroy(() => {
        vivo = false;
        parar();
      });
      void import('three').then((T) => {
        if (vivo) parar = this.iniciar(T, this.lienzo().nativeElement);
      }).catch(() => {});
    });
  }

  private iniciar(T: typeof THREE, canvas: HTMLCanvasElement): () => void {
    let renderer: THREE.WebGLRenderer;
    try {
      renderer = new T.WebGLRenderer({ canvas, alpha: true, antialias: false, powerPreference: 'low-power' });
    } catch {
      return () => {};
    }
    renderer.setPixelRatio(Math.min(devicePixelRatio, 1.5));
    renderer.setClearColor(0x000000, 0);
    const scene = new T.Scene();
    const cam = new T.OrthographicCamera(-1, 1, 1, -1, 0.1, 2000);
    cam.position.z = 500;
    scene.add(new T.AmbientLight(0xffffff, 0.55));
    // red flash in front of the clouds: lights their faces red while the bolt itself stays behind them
    const flash = new T.PointLight(0xff2a3d, 0, 0, 0);
    flash.position.set(0, 0, 400);
    scene.add(flash);

    const humoTex = new T.CanvasTexture(textura(256, 70, 1));
    const nubes: { m: THREE.Mesh; giro: number; fase: number; x: number; amp: number }[] = [];
    const humos: { m: THREE.Mesh; v: number }[] = [];
    const geo = new T.PlaneGeometry(1, 1);
    const matNube = new T.MeshLambertMaterial({ map: humoTex, transparent: true, depthWrite: false, color: 0x3a3234, opacity: 0.95 });
    const matBorde = new T.MeshLambertMaterial({ map: humoTex, transparent: true, depthWrite: false, color: 0x6a5e61, opacity: 0.35 });
    const matHumo = new T.MeshBasicMaterial({ map: humoTex, transparent: true, depthWrite: false, color: 0x9ca3af, opacity: 0.07 });

    const rayoTex = new T.CanvasTexture(rayo(256, 640));
    const matRayo = new T.MeshBasicMaterial({ map: rayoTex, transparent: true, depthWrite: false, blending: T.AdditiveBlending, opacity: 0 });
    const rayos = [new T.Mesh(geo, matRayo), new T.Mesh(geo, matRayo.clone())];
    for (const r of rayos) {
      r.position.z = -100;
      scene.add(r);
    }

    let W = 0;
    let H = 0;
    const montar = () => {
      W = innerWidth;
      H = innerHeight;
      renderer.setSize(W, H, false);
      cam.left = -W / 2;
      cam.right = W / 2;
      cam.top = H / 2;
      cam.bottom = -H / 2;
      cam.updateProjectionMatrix();
      for (const n of nubes) scene.remove(n.m);
      for (const h of humos) scene.remove(h.m);
      nubes.length = 0;
      humos.length = 0;
      const movil = W < 768;
      const porLado = movil ? 7 : 13;
      const escala = movil ? 0.55 : W < 1024 ? 0.8 : 1;
      let semilla = 7;
      const rnd = () => ((semilla = (semilla * 9301 + 49297) % 233280) / 233280);
      for (const lado of [-1, 1]) {
        for (let i = 0; i < porLado; i++) {
          const s = (280 + rnd() * 420) * escala;
          const x = lado * (W / 2 - rnd() * W * (movil ? 0.22 : 0.2));
          const y = -H / 2 + ((i + rnd()) / porLado) * H * 1.1;
          // a lit rim slightly above, then the dark body (puffs read as billows)
          const borde = new T.Mesh(geo, matBorde);
          borde.scale.set(s * 1.04, s * 0.95, 1);
          borde.position.set(x, y + s * 0.06, i * 2);
          const cuerpo = new T.Mesh(geo, matNube);
          cuerpo.scale.set(s, s * 0.9, 1);
          cuerpo.position.set(x, y, i * 2 + 1);
          cuerpo.rotation.z = borde.rotation.z = rnd() * Math.PI * 2;
          for (const m of [borde, cuerpo]) {
            scene.add(m);
            nubes.push({ m, giro: (rnd() - 0.5) * 0.0006, fase: rnd() * 6.28, x, amp: 6 + rnd() * 14 });
          }
        }
      }
      for (let i = 0; i < (movil ? 5 : 9); i++) {
        const m = new T.Mesh(geo, matHumo);
        const s = (420 + rnd() * 520) * escala;
        m.scale.set(s, s * 0.35, 1);
        m.position.set(-W / 2 + rnd() * W, -H / 2 + rnd() * H * 0.22, 60 + i);
        scene.add(m);
        humos.push({ m, v: (rnd() - 0.5) * 0.25 });
      }
      // bolts sit behind the inner edge of each cloud bank
      rayos[0].scale.set(170 * escala, 430 * escala, 1);
      rayos[1].scale.set(130 * escala, 340 * escala, 1);
      rayos[0].position.set(-W / 2 + W * (movil ? 0.2 : 0.16), H * 0.18, -100);
      rayos[1].position.set(W / 2 - W * (movil ? 0.2 : 0.17), H * 0.25, -100);
      rayos[1].scale.x *= -1;
    };
    montar();

    // strike: flash curve (0–1) over time; next one in 4–9 s
    const curva = [[0, 0], [40, 1], [100, 0.15], [170, 0.85], [280, 1], [700, 0]] as const;
    let inicio = -1;
    let cual = 0;
    let proximo = performance.now() + 2500;
    this.golpe = () => {
      inicio = performance.now();
      cual = 0;
    };
    const valor = (t: number) => {
      for (let i = 1; i < curva.length; i++) {
        if (t <= curva[i][0]) {
          const [t0, v0] = curva[i - 1];
          const [t1, v1] = curva[i];
          return v0 + ((v1 - v0) * (t - t0)) / (t1 - t0);
        }
      }
      return 0;
    };

    // out of view (the visitor is reading the footer): nothing to render
    let visible = true;
    const io = new IntersectionObserver(([e]) => {
      visible = e.isIntersecting;
    });
    io.observe(canvas);

    let raf = 0;
    const frame = (now: number) => {
      raf = requestAnimationFrame(frame);
      if (document.hidden || !visible) return;
      if (inicio < 0 && now > proximo) {
        inicio = now;
        cual = Math.random() < 0.5 ? 0 : 1;
      }
      let v = 0;
      if (inicio >= 0) {
        const t = now - inicio;
        v = valor(t);
        if (t > curva[curva.length - 1][0]) {
          inicio = -1;
          proximo = now + 4000 + Math.random() * 5000;
        }
      }
      flash.intensity = v * 2.2;
      flash.position.x = rayos[cual].position.x * 0.8;
      flash.position.y = rayos[cual].position.y;
      (rayos[cual].material as THREE.MeshBasicMaterial).opacity = v;
      (rayos[1 - cual].material as THREE.MeshBasicMaterial).opacity = v * 0.25;
      const s = now / 1000;
      for (const n of nubes) {
        n.m.rotation.z += n.giro;
        n.m.position.x = n.x + Math.sin(s * 0.15 + n.fase) * n.amp;
      }
      for (const h of humos) {
        h.m.position.x += h.v;
        const half = W / 2 + h.m.scale.x / 2;
        if (h.m.position.x > half) h.m.position.x = -half;
        if (h.m.position.x < -half) h.m.position.x = half;
      }
      renderer.render(scene, cam);
    };
    raf = requestAnimationFrame(frame);
    let t: ReturnType<typeof setTimeout> | undefined;
    const alCambiar = () => {
      clearTimeout(t);
      t = setTimeout(montar, 150);
    };
    addEventListener('resize', alCambiar);

    return () => {
      this.golpe = null;
      cancelAnimationFrame(raf);
      io.disconnect();
      clearTimeout(t);
      removeEventListener('resize', alCambiar);
      geo.dispose();
      humoTex.dispose();
      rayoTex.dispose();
      for (const m of [matNube, matBorde, matHumo, matRayo, rayos[1].material as THREE.Material]) m.dispose();
      renderer.dispose();
    };
  }
}

/** Soft puff texture: many radial blobs inside a circle (white, alpha only). */
function textura(n: number, blobs: number, alfa: number): HTMLCanvasElement {
  const c = document.createElement('canvas');
  c.width = c.height = n;
  const g = c.getContext('2d')!;
  let semilla = 3;
  const rnd = () => ((semilla = (semilla * 9301 + 49297) % 233280) / 233280);
  for (let i = 0; i < blobs; i++) {
    const a = rnd() * Math.PI * 2;
    const d = Math.sqrt(rnd()) * n * 0.26;
    const x = n / 2 + Math.cos(a) * d;
    const y = n / 2 + Math.sin(a) * d;
    const r = n * (0.1 + rnd() * 0.16);
    const gr = g.createRadialGradient(x, y, 0, x, y, r);
    gr.addColorStop(0, `rgba(255,255,255,${alfa * 0.6})`);
    gr.addColorStop(0.55, `rgba(255,255,255,${alfa * 0.4})`);
    gr.addColorStop(1, 'rgba(255,255,255,0)');
    g.fillStyle = gr;
    g.beginPath();
    g.arc(x, y, r, 0, Math.PI * 2);
    g.fill();
  }
  return c;
}

/** Red jagged bolt with two branches and glow (Figma «FX / Rayo»). */
function rayo(w: number, h: number): HTMLCanvasElement {
  const c = document.createElement('canvas');
  c.width = w;
  c.height = h;
  const g = c.getContext('2d')!;
  const tramos: [number, number][][] = [
    [[0.66, 0], [0.58, 0.13], [0.71, 0.15], [0.52, 0.34], [0.66, 0.36], [0.38, 0.6], [0.55, 0.62], [0.27, 0.88], [0.36, 1]],
    [[0.52, 0.34], [0.31, 0.43], [0.37, 0.44], [0.16, 0.54]],
    [[0.66, 0.36], [0.86, 0.47], [0.8, 0.48], [0.97, 0.6]],
  ];
  const trazar = (ancho: number, color: string, blur: number) => {
    g.lineJoin = 'miter';
    g.lineCap = 'round';
    g.strokeStyle = color;
    g.shadowColor = '#ff2a3d';
    g.shadowBlur = blur;
    tramos.forEach((t, i) => {
      g.lineWidth = i ? ancho * 0.6 : ancho;
      g.beginPath();
      t.forEach(([x, y], j) => (j ? g.lineTo(x * w, y * h) : g.moveTo(x * w, y * h)));
      g.stroke();
    });
  };
  trazar(10, 'rgba(255,42,61,0.35)', 30);
  trazar(3.5, '#ff5a66', 18);
  trazar(1.2, '#ffe3e6', 0);
  return c;
}
