import { A11yModule } from '@angular/cdk/a11y';
import { ChangeDetectionStrategy, Component, DestroyRef, ElementRef, Injector, afterNextRender, computed, effect, inject, input, output, signal, untracked, viewChild } from '@angular/core';
import { GrAlert, GrBadge, GrButton, GrEmpty, GrIcon, GrIconButton, GrSkeleton, GrToasts, confetti } from '@grcup/ui';
import { Auth } from '../../core/auth';
import { Realtime } from '../../core/realtime';
import { Confirm, errText } from '../../shared/ui';
import { SorteoApi, type ListaParticipantes, type ResultadoSorteo } from './sorteo-api';

const TAU = Math.PI * 2;
const DURACION_GIRO_MS = 4800;
const MAX_SECTORES = 16;
const COLORES_CONFETI = ['#c42b3e', '#e6606b', '#f4f4f5', '#22c55e', '#f9a8d4', '#f5d68a', '#ffd166'];

const reducido = (): boolean => typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;
const formatoFecha = new Intl.DateTimeFormat('es-ES', { dateStyle: 'medium', timeStyle: 'short', hour12: false, timeZone: 'Europe/Madrid' });
const fechaHora = (iso: string): string => formatoFecha.format(new Date(iso));
const normalizarAngulo = (a: number): number => ((a % TAU) + TAU) % TAU;

interface SectorRueda {
  id: string;
  nombre: string;
}

/** Truncates a name with an ellipsis so it fits the radial space of its sector. */
function recortarTexto(ctx: CanvasRenderingContext2D, texto: string, maxWidth: number): string {
  if (maxWidth <= 0 || !texto) return '';
  if (ctx.measureText(texto).width <= maxWidth) return texto;
  const sufijo = '…';
  let lo = 0;
  let hi = texto.length;
  while (lo < hi) {
    const mid = Math.ceil((lo + hi) / 2);
    if (ctx.measureText(texto.slice(0, mid).trimEnd() + sufijo).width <= maxWidth) lo = mid;
    else hi = mid - 1;
  }
  return lo > 0 ? texto.slice(0, lo).trimEnd() + sufijo : sufijo;
}

/**
 * «Sortear» tab: runs the server-side uniform draw (the winner always comes from the backend), spins a circular
 * canvas wheel until that winning sector settles under the pointer (instant winner under prefers-reduced-motion),
 * then opens a winner modal with confetti bursts.
 */
@Component({
  selector: 'bo-sorteo-sortear',
  imports: [A11yModule, GrAlert, GrBadge, GrButton, GrEmpty, GrIcon, GrSkeleton],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:keydown.escape)': 'onEscape()' },
  template: `
    <section class="mx-auto flex w-full max-w-4xl flex-col gap-5">
      @let ps = participantes();
      @let hs = historial();
      @if (ps === null || hs === null) {
        <gr-empty icon="wifi-off" title="No se pudo cargar el sorteo">
          <button grButton (click)="cargar()">Reintentar</button>
        </gr-empty>
      } @else if (ps === undefined || hs === undefined) {
        <gr-skeleton class="h-80 rounded-lg" />
        <gr-skeleton class="h-48 rounded-lg" />
      } @else {
        @if (!puedeSortear()) {
          <gr-alert tone="warning" title="Tu rol no puede realizar el sorteo">
            Hace falta el permiso «sorteo.sortear» para elegir al ganador.
          </gr-alert>
        }

        @if (!ps.total) {
          <section class="rounded-lg border border-line-subtle bg-bg-card p-4 sm:p-6">
            <gr-empty icon="users" title="Todavía no hay participantes" text="Añade participantes en la pestaña Participantes antes de realizar el sorteo.">
              <button grButton variant="primary" (click)="irParticipantes.emit()">Ir a Participantes</button>
            </gr-empty>
          </section>
        } @else {
          <section class="flex flex-col gap-5 rounded-lg border border-line-subtle bg-bg-card p-4 sm:p-6">
            <div class="flex flex-wrap items-start justify-between gap-3">
              <div>
                <h2 class="text-ui-h5">Máquina de sorteo</h2>
                <p class="mt-1 text-body-s text-text-tertiary">El ganador se elige en el servidor con aleatoriedad uniforme entre los {{ ps.total }} participantes.</p>
              </div>
              <gr-badge tone="accent">{{ ps.total }} {{ ps.total === 1 ? 'participante' : 'participantes' }}</gr-badge>
            </div>

            <div class="relative overflow-hidden rounded-lg border border-line-strong bg-[radial-gradient(120%_100%_at_50%_0%,#251518_0%,#170e10_55%,#0d0809_100%)] px-2 py-5 shadow-[inset_0_0_50px_rgb(0_0_0/0.65)] sm:px-6 sm:py-7">
              <div class="pointer-events-none absolute inset-0" aria-hidden="true" style="background: radial-gradient(55% 45% at 50% 42%, rgb(196 43 62 / 0.22), transparent 70%);"></div>
              <div class="relative mx-auto w-full max-w-[460px]">
                <div #ruedaWrap class="relative aspect-square w-full min-w-0 select-none">
                  <canvas #ruedaCanvas class="block size-full" aria-hidden="true"></canvas>
                  <!-- fixed pointer / horn at the top -->
                  <div class="pointer-events-none absolute top-0 left-1/2 z-20 -translate-x-1/2 -translate-y-[28%]" aria-hidden="true">
                    <div class="flex flex-col items-center drop-shadow-[0_5px_10px_rgba(0,0,0,0.65)]">
                      <span class="flex size-8 items-center justify-center rounded-full border-2 border-[#f4e3c2] bg-gradient-to-b from-[#8e2130] to-[#4a0f19] text-[#f7e8c8] sm:size-10">
                        <gr-icon name="sparkles" [size]="16" />
                      </span>
                      <span class="-mt-1 block h-0 w-0 border-x-[8px] border-t-[13px] border-x-transparent border-t-[#f4e3c2] sm:border-x-[10px] sm:border-t-[15px]"></span>
                    </div>
                  </div>
                  <!-- central hub -->
                  <div class="pointer-events-none absolute top-1/2 left-1/2 z-10 flex aspect-square w-[24%] -translate-x-1/2 -translate-y-1/2 flex-col items-center justify-center gap-0.5 rounded-full border-2 border-[#e7c98f]/75 bg-[radial-gradient(circle_at_35%_28%,#701b2a_0%,#2a0d12_66%,#13090b_100%)] text-[#f4e3c2] shadow-[0_0_0_5px_rgb(18_13_14/0.55),inset_0_1px_0_rgb(255_255_255/0.18),0_8px_22px_rgb(0_0_0/0.55)]" aria-hidden="true">
                    <gr-icon name="gift" [size]="hubIconSize()" />
                    <span class="text-[7px] leading-none font-semibold tracking-[0.18em] uppercase text-[#f4e3c2]/80 sm:text-[9px]">Sorteo</span>
                  </div>
                </div>

                <div class="mt-3 flex flex-col items-center gap-0.5 text-center">
                  <span class="text-mono-xs tracking-[0.18em] text-text-tertiary uppercase">{{ textoEstado() }}</span>
                  <span class="max-w-full break-words font-display text-[22px] leading-tight tracking-wide text-text-primary uppercase sm:text-[28px]">{{ nombreVisible() }}</span>
                  @if (ps.total > maxSectores) {
                    <p class="mt-1 max-w-md text-body-xs text-text-tertiary">La ruleta muestra {{ maxSectores }} de los {{ ps.total }} participantes; el sorteo es entre todos.</p>
                  }
                </div>
              </div>
            </div>

            <p class="sr-only" aria-live="assertive" aria-atomic="true">{{ anuncio() }}</p>

            <div class="flex flex-col items-stretch gap-3 sm:flex-row sm:items-center sm:justify-center">
              <button type="button" grButton variant="primary" size="l" icon="shuffle" class="w-full sm:w-auto sm:px-8"
                [loading]="sorteoEnCurso() && !animando()" [disabled]="!puedeSortear() || animando() || sorteoEnCurso()" (click)="realizar()">
                Realizar sorteo
              </button>
            </div>
            @if (errorSorteo(); as e) { <p class="text-center text-body-s text-error" role="alert">{{ e }}</p> }
          </section>
        }

        <section class="rounded-lg border border-line-subtle bg-bg-card p-4 sm:p-6">
          <h2 class="text-ui-h5">Ganadores de este sorteo</h2>
          @if (!hs.length) {
            <gr-empty icon="gift" title="Aún no hay ganadores en este sorteo" class="mt-2" />
          } @else {
            <ul class="mt-4 flex flex-col divide-y divide-line-subtle">
              @for (x of hs; track x.id) {
                <li class="flex flex-col gap-1 py-3 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
                  <div class="min-w-0">
                    <p class="break-words text-label-m text-text-primary">{{ x.participanteNombre }}</p>
                    <p class="text-body-xs text-text-tertiary">Entre {{ x.total }} {{ x.total === 1 ? 'participante' : 'participantes' }} · {{ x.actor }}</p>
                  </div>
                  <p class="shrink-0 text-body-xs text-text-tertiary">{{ fechaHora(x.createdAt) }}</p>
                  @if (puedeBorrar()) { <button type="button" class="flex size-9 shrink-0 items-center justify-center rounded-md border border-line-subtle text-text-tertiary transition-colors hover:border-error hover:text-error" [attr.aria-label]="'Quitar el ganador de la lista'" (click)="quitarGanador(x)"><gr-icon name="trash" [size]="16" /></button> }
                </li>
              }
            </ul>
          }
        </section>
      }
    </section>

    @if (modal()) {
      @if (resultado(); as r) {
        <div class="fixed inset-0 z-[70] flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm" (click)="cerrarModal()">
          <div class="relative flex w-full max-w-lg flex-col items-center gap-4 overflow-hidden rounded-2xl border border-[#e7c98f]/45 bg-bg-card p-6 text-center shadow-[0_24px_80px_rgba(0,0,0,0.65)] sm:p-8"
            role="dialog" aria-modal="true" aria-labelledby="sorteo-ganador-titulo" aria-describedby="sorteo-ganador-detalle" cdkTrapFocus [cdkTrapFocusAutoCapture]="true" (click)="$event.stopPropagation()">
            <div class="pointer-events-none absolute inset-x-0 top-0 h-32" style="background: radial-gradient(60% 100% at 50% 0%, rgb(245 214 138 / 0.22), transparent 72%);" aria-hidden="true"></div>
            <div class="pointer-events-none absolute -top-16 -left-16 size-40 rounded-full bg-accent/15 blur-3xl" aria-hidden="true"></div>
            <div class="pointer-events-none absolute -right-16 -bottom-16 size-40 rounded-full bg-[#f5d68a]/10 blur-3xl" aria-hidden="true"></div>
            <span class="relative flex size-16 items-center justify-center rounded-full border border-[#f5d68a]/55 bg-accent/15 text-[#f7e3ba] shadow-[0_0_36px_rgba(245,214,138,0.35)] sm:size-[72px]">
              <gr-icon name="trophy" [size]="32" />
              <gr-icon name="sparkles" [size]="14" class="absolute -top-1 -right-1 text-[#f5d68a]" />
            </span>
            <div class="relative flex flex-col gap-1">
              <p class="text-label-s tracking-[0.2em] text-[#e7c98f] uppercase">Ganador del sorteo</p>
              <h2 id="sorteo-ganador-titulo" class="break-words font-display text-[34px] leading-[1.05] text-text-primary uppercase sm:text-[46px]">{{ r.participanteNombre }}</h2>
            </div>
            <p id="sorteo-ganador-detalle" class="relative text-body-s text-text-secondary">Elegido entre {{ r.total }} {{ r.total === 1 ? 'participante' : 'participantes' }} · {{ fechaHora(r.createdAt) }}</p>
            <div class="relative mt-2 flex w-full flex-col gap-2 sm:flex-row sm:justify-center">
              <button type="button" grButton variant="secondary" size="l" (click)="cerrarModal()">Cerrar</button>
              <button type="button" grButton variant="primary" size="l" icon="shuffle" [disabled]="!puedeSortear()" (click)="volverASortear()">Volver a sortear</button>
            </div>
          </div>
        </div>
      }
    }
  `,
})
export class SorteoSortear {
  readonly cid = input.required<string>();
  readonly sorteoId = input.required<string>();
  readonly itemId = input('');
  readonly irParticipantes = output<void>();

  private readonly api = inject(SorteoApi);
  private readonly auth = inject(Auth);
  private readonly confirm = inject(Confirm);
  private readonly toasts = inject(GrToasts);
  private readonly realtime = inject(Realtime);
  private readonly injector = inject(Injector);
  private readonly ruedaWrapEl = viewChild<ElementRef<HTMLDivElement>>('ruedaWrap');
  private readonly ruedaCanvasEl = viewChild<ElementRef<HTMLCanvasElement>>('ruedaCanvas');

  protected readonly maxSectores = MAX_SECTORES;
  protected readonly participantes = signal<ListaParticipantes | null | undefined>(undefined);
  protected readonly historial = signal<ResultadoSorteo[] | null | undefined>(undefined);
  protected readonly sorteoEnCurso = signal(false);
  protected readonly animando = signal(false);
  protected readonly resultado = signal<ResultadoSorteo | null>(null);
  protected readonly modal = signal(false);
  protected readonly errorSorteo = signal<string | null>(null);
  protected readonly puedeSortear = computed(() => this.auth.can(this.cid(), 'sorteo.sortear'));
  protected readonly puedeBorrar = computed(() => this.auth.can(this.cid(), 'sorteo.gestionar'));
  protected readonly tamanoRueda = signal(0);
  protected readonly hubIconSize = computed(() => Math.max(18, Math.round(this.tamanoRueda() * 0.055)));

  /** Sectors of the wheel (all participants up to 16; a sample that always includes the winner above that). */
  private readonly muestra = signal<SectorRueda[]>([]);
  private readonly indiceGanador = signal<number | null>(null);

  protected readonly ultimo = computed(() => this.historial()?.[0] ?? null);
  protected readonly nombreVisible = computed(() => {
    if (this.animando()) return '¿Quién ganará?';
    const r = this.resultado();
    if (this.modal() && r) return r.participanteNombre;
    return this.ultimo()?.participanteNombre ?? r?.participanteNombre ?? '¿Quién ganará?';
  });
  protected readonly textoEstado = computed(() => {
    if (this.animando()) return 'Girando…';
    if (this.sorteoEnCurso()) return 'Eligiendo ganador…';
    return this.ultimo() || this.resultado() ? 'Último ganador' : 'Listo para sortear';
  });
  protected readonly anuncio = computed(() => {
    const r = this.resultado();
    return r && !this.animando() && !this.sorteoEnCurso() ? `Ha ganado ${r.participanteNombre}, elegido entre ${r.total} participantes.` : '';
  });
  protected readonly fechaHora = fechaHora;

  private destruido = false;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private giro: Animation | null = null;
  private carga = 0;
  private rotacion = 0;
  private tamano = 0;
  private dpr = 1;

  constructor() {
    effect((onCleanup) => {
      const canvas = this.ruedaCanvasEl()?.nativeElement;
      const wrap = this.ruedaWrapEl()?.nativeElement;
      if (!canvas || !wrap || typeof window === 'undefined') return;
      untracked(() => {
        this.redimensionarCanvas();
        this.dibujar();
      });
      let ro: ResizeObserver | undefined;
      if (typeof ResizeObserver !== 'undefined') {
        ro = new ResizeObserver(() => {
          if (this.destruido) return;
          this.redimensionarCanvas();
          this.dibujar();
        });
        ro.observe(wrap);
      }
      const onResize = () => {
        if (this.destruido) return;
        this.redimensionarCanvas();
        this.dibujar();
      };
      window.addEventListener('resize', onResize);
      onCleanup(() => {
        ro?.disconnect();
        window.removeEventListener('resize', onResize);
      });
    });
    effect(() => {
      this.muestra();
      this.indiceGanador();
      this.dibujar();
    });
    effect(() => {
      const cid = this.cid();
      const sid = this.sorteoId();
      untracked(() => {
        clearTimeout(this.timer);
        this.giro?.cancel();
        this.animando.set(false);
        this.sorteoEnCurso.set(false);
        this.resultado.set(null);
        this.modal.set(false);
        this.errorSorteo.set(null);
        if (cid && sid) void this.cargar();
      });
    });
    const sub = this.realtime.events.subscribe((e) => {
      if (e.tipo !== 'sorteo.participantes_actualizados' && e.tipo !== 'sorteo.realizado') return;
      if (!esteSorteo(e.datos, this.sorteoId())) return;
      this.programarRefresco();
    });
    const resync = this.realtime.resync.subscribe(() => this.programarRefresco());
    inject(DestroyRef).onDestroy(() => {
      this.destruido = true;
      clearTimeout(this.timer);
      this.giro?.cancel();
      sub.unsubscribe();
      resync.unsubscribe();
    });
  }

  protected async cargar(silencioso = false): Promise<void> {
    const cid = this.cid();
    const sid = this.sorteoId();
    if (!cid || !sid) return;
    const carga = ++this.carga;
    if (!silencioso) {
      this.participantes.set(undefined);
      this.historial.set(undefined);
    }
    try {
      const [ps, hs] = await Promise.all([this.api.muestra(cid, sid, MAX_SECTORES), this.api.historial(cid, sid)]);
      if (this.destruido || cid !== this.cid() || sid !== this.sorteoId() || carga !== this.carga) return;
      this.participantes.set(ps);
      this.historial.set(hs);
      if (!this.animando() && !this.sorteoEnCurso() && !this.resultado()) {
        this.muestra.set(ps.items);
        this.indiceGanador.set(null);
        if (!silencioso) this.rotacion = 0;
        afterNextRender(() => {
          if (this.destruido) return;
          this.redimensionarCanvas();
          this.dibujar();
        }, { injector: this.injector });
      }
    } catch {
      if (!silencioso && !this.destruido && cid === this.cid() && sid === this.sorteoId() && carga === this.carga) {
        this.participantes.set(null);
        this.historial.set(null);
      }
    }
  }

  private programarRefresco(): void {
    clearTimeout(this.timer);
    this.timer = setTimeout(() => void this.cargar(true), 400);
  }

  protected async realizar(): Promise<void> {
    if (!this.puedeSortear() || this.sorteoEnCurso() || this.animando()) return;
    const cid = this.cid();
    const sid = this.sorteoId();
    const ps = this.participantes();
    if (!cid || !sid || !ps?.total) return;
    this.modal.set(false);
    this.resultado.set(null);
    this.errorSorteo.set(null);
    this.indiceGanador.set(null);
    this.sorteoEnCurso.set(true);
    let res: ResultadoSorteo;
    try {
      res = await this.api.realizarSorteo(cid, sid, this.itemId());
    } catch (e) {
      if (this.destruido || cid !== this.cid() || sid !== this.sorteoId()) return;
      this.sorteoEnCurso.set(false);
      this.errorSorteo.set(errText(e, 'No se pudo realizar el sorteo.'));
      return;
    }
    if (this.destruido || cid !== this.cid() || sid !== this.sorteoId()) return;
    this.historial.update((h) => (h ? [res, ...h.filter((x) => x.id !== res.id)].slice(0, 100) : h));
    const actuales = this.participantes() ?? ps;
    const ganador = { id: res.participanteId, nombre: res.participanteNombre };
    const sectores: SectorRueda[] = actuales.items.slice();
    let idx = sectores.findIndex((p) => p.id === ganador.id);
    if (idx < 0) idx = Math.min(sectores.length, MAX_SECTORES - 1);
    sectores[idx] = ganador;

    this.muestra.set(sectores);
    const paso = TAU / sectores.length;
    const destino = normalizarAngulo(-(idx + 0.5) * paso);
    const canvas = this.ruedaCanvasEl()?.nativeElement;
    if (!reducido() && canvas?.animate) {
      this.animando.set(true);
      this.dibujar();
      if (!(await this.animarHasta(canvas, destino, paso)) || this.destruido || cid !== this.cid() || sid !== this.sorteoId()) return;
    }
    this.rotacion = destino;
    this.indiceGanador.set(idx);
    this.dibujar();
    this.mostrarGanador(res);
  }

  private async animarHasta(canvas: HTMLCanvasElement, destino: number, paso: number): Promise<boolean> {
    const vueltas = 6 + Math.floor(Math.random() * 2);
    const avance = vueltas * TAU + normalizarAngulo(destino - this.rotacion);
    const rebote = Math.max(0.035, Math.min(0.15, paso * 0.13));
    // Keep the wheel rasterized during the spin; the browser animates only its transform.
    const fotogramas = Array.from({ length: 97 }, (_, i) => {
      const t = i / 96;
      const u = (t - 0.86) / 0.14;
      const angulo = t < 0.86
        ? (avance + rebote) * (1 - Math.pow(1 - t / 0.86, 3.6))
        : avance + rebote * Math.cos(u * Math.PI * 2.5) * Math.pow(Math.max(0, 1 - u), 1.8);
      return { transform: `rotate(${angulo}rad)` };
    });
    const giro = canvas.animate(fotogramas, { duration: DURACION_GIRO_MS, fill: 'forwards' });
    this.giro = giro;
    try {
      await giro.finished;
      return true;
    } catch {
      return false;
    } finally {
      giro.cancel();
      if (this.giro === giro) this.giro = null;
    }
  }

  private redimensionarCanvas(): void {
    const canvas = this.ruedaCanvasEl()?.nativeElement;
    if (!canvas || typeof window === 'undefined') return;
    const wrap = this.ruedaWrapEl()?.nativeElement;
    const ancho = Math.floor(wrap?.getBoundingClientRect().width || canvas.getBoundingClientRect().width || 0);
    if (ancho <= 0) return;
    const dpr = Math.min(Math.max(window.devicePixelRatio || 1, 1), 3);
    const px = Math.round(ancho * dpr);
    if (canvas.width !== px || canvas.height !== px) {
      canvas.width = px;
      canvas.height = px;
    }
    this.tamano = ancho;
    this.dpr = dpr;
    if (this.tamanoRueda() !== ancho) this.tamanoRueda.set(ancho);
  }

  private dibujar(): void {
    if (typeof window === 'undefined') return;
    const canvas = this.ruedaCanvasEl()?.nativeElement;
    const size = this.tamano;
    if (!canvas || size <= 0) return;
    const ctx = canvas.getContext('2d');
    if (!ctx) return;
    ctx.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
    ctx.clearRect(0, 0, size, size);

    const sectores = this.muestra();
    const n = sectores.length;
    const cx = size / 2;
    const cy = size / 2;
    const R = size / 2 - Math.max(2, size * 0.012);
    const rSect = R * 0.86;
    const rHub = R * 0.265;
    const rot = this.rotacion;
    const idxGanador = this.indiceGanador();

    // Outer shadow + glow
    ctx.save();
    ctx.beginPath();
    ctx.arc(cx, cy, R, 0, TAU);
    ctx.shadowColor = 'rgba(0, 0, 0, 0.6)';
    ctx.shadowBlur = size * 0.05;
    ctx.fillStyle = '#120a0c';
    ctx.fill();
    ctx.restore();

    // Metallic rim
    const rim = ctx.createRadialGradient(cx - R * 0.25, cy - R * 0.3, R * 0.72, cx, cy, R);
    rim.addColorStop(0, '#4a2027');
    rim.addColorStop(0.55, '#241014');
    rim.addColorStop(1, '#11090b');
    ctx.beginPath();
    ctx.arc(cx, cy, R, 0, TAU);
    ctx.fillStyle = rim;
    ctx.fill();
    const metal = ctx.createLinearGradient(cx - R, cy - R, cx + R, cy + R);
    metal.addColorStop(0, '#f3e0b9');
    metal.addColorStop(0.28, '#b98a4e');
    metal.addColorStop(0.55, '#5a3520');
    metal.addColorStop(0.78, '#e2c48b');
    metal.addColorStop(1, '#8a5a2e');
    ctx.lineWidth = Math.max(1.5, size * 0.005);
    ctx.strokeStyle = metal;
    ctx.beginPath();
    ctx.arc(cx, cy, R - ctx.lineWidth / 2, 0, TAU);
    ctx.stroke();

    // Rim lights (alternating cream/red bulbs with soft glow)
    const numLuces = size >= 360 ? 28 : 24;
    const rLuces = (rSect + R) / 2 + R * 0.005;
    for (let i = 0; i < numLuces; i++) {
      const a = (i / numLuces) * TAU;
      const x = cx + Math.cos(a) * rLuces;
      const y = cy + Math.sin(a) * rLuces;
      const radio = Math.max(1.4, size * 0.0065);
      const color = i % 2 === 0 ? '#f6e6c4' : '#e6606b';
      ctx.save();
      ctx.shadowColor = color;
      ctx.shadowBlur = size * 0.018;
      ctx.fillStyle = color;
      ctx.beginPath();
      ctx.arc(x, y, radio, 0, TAU);
      ctx.fill();
      ctx.restore();
    }

    if (n > 0) {
      const step = TAU / n;
      // Base sectors: burgundy / cream alternation (dark last sector when n is odd to avoid a repeat at the seam)
      for (let i = 0; i < n; i++) {
        const start = -Math.PI / 2 + rot + i * step;
        const end = start + step;
        const ultimoOscuro = n % 2 === 1 && i === n - 1;
        const fill = ultimoOscuro ? '#2a1116' : i % 2 === 0 ? '#6b1725' : '#f0e2cf';
        ctx.beginPath();
        ctx.moveTo(cx, cy);
        ctx.arc(cx, cy, rSect, start, end);
        ctx.closePath();
        ctx.fillStyle = fill;
        ctx.fill();
      }

      // Depth / lighting overlay over all sectors
      ctx.save();
      ctx.beginPath();
      ctx.arc(cx, cy, rSect, 0, TAU);
      ctx.clip();
      const depth = ctx.createRadialGradient(cx - R * 0.16, cy - R * 0.2, rHub * 0.7, cx, cy, rSect);
      depth.addColorStop(0, 'rgba(255, 255, 255, 0.10)');
      depth.addColorStop(0.38, 'rgba(255, 255, 255, 0)');
      depth.addColorStop(1, 'rgba(0, 0, 0, 0.22)');
      ctx.fillStyle = depth;
      ctx.fillRect(cx - rSect, cy - rSect, rSect * 2, rSect * 2);
      ctx.restore();

      // Winner sector highlight / glow
      if (idxGanador !== null && idxGanador >= 0 && idxGanador < n) {
        const start = -Math.PI / 2 + rot + idxGanador * step;
        const end = start + step;
        ctx.save();
        ctx.beginPath();
        ctx.moveTo(cx, cy);
        ctx.arc(cx, cy, rSect, start, end);
        ctx.closePath();
        const glow = ctx.createRadialGradient(cx, cy, rHub, cx, cy, rSect);
        glow.addColorStop(0, 'rgba(255, 226, 160, 0.16)');
        glow.addColorStop(1, 'rgba(255, 214, 128, 0.44)');
        ctx.fillStyle = glow;
        ctx.fill();
        ctx.shadowColor = 'rgba(250, 210, 110, 0.95)';
        ctx.shadowBlur = size * 0.04;
        ctx.strokeStyle = '#ffe6ad';
        ctx.lineWidth = Math.max(2, size * 0.008);
        ctx.beginPath();
        ctx.arc(cx, cy, rSect - ctx.lineWidth / 2, start, end);
        ctx.stroke();
        ctx.restore();
      }

      // Sector separators
      ctx.save();
      ctx.strokeStyle = 'rgba(18, 10, 12, 0.55)';
      ctx.lineWidth = Math.max(1, size * 0.0022);
      for (let i = 0; i < n; i++) {
        const a = -Math.PI / 2 + rot + i * step;
        ctx.beginPath();
        ctx.moveTo(cx + Math.cos(a) * rHub, cy + Math.sin(a) * rHub);
        ctx.lineTo(cx + Math.cos(a) * rSect, cy + Math.sin(a) * rSect);
        ctx.stroke();
      }
      ctx.restore();

      // Radial names (flipped on the left half so they always read upright-ish; truncated to fit)
      const fontPx = Math.max(10, Math.min(22, size * (n > 12 ? 0.028 : n > 6 ? 0.036 : 0.048)));
      const pad = Math.max(4, size * 0.015);
      const anchoTexto = Math.max(12, rSect - rHub - pad * 2);
      ctx.font = `600 ${fontPx}px Inter, system-ui, -apple-system, "Segoe UI", sans-serif`;
      ctx.textBaseline = 'middle';
      ctx.textAlign = 'left';
      for (let i = 0; i < n; i++) {
        const centro = -Math.PI / 2 + rot + i * step + step / 2;
        const flip = Math.cos(centro) < 0;
        const ultimoOscuro = n % 2 === 1 && i === n - 1;
        const colorTexto = ultimoOscuro ? '#f4e3c2' : i % 2 === 0 ? '#f6ead8' : '#2a1014';
        const texto = recortarTexto(ctx, sectores[i].nombre, anchoTexto);
        if (!texto) continue;
        ctx.save();
        ctx.translate(cx, cy);
        ctx.rotate(flip ? centro + Math.PI : centro);
        ctx.fillStyle = colorTexto;
        if (colorTexto === '#f6ead8' || ultimoOscuro) {
          ctx.shadowColor = 'rgba(0, 0, 0, 0.45)';
          ctx.shadowBlur = Math.max(1, size * 0.004);
        }
        const x = flip ? -(rSect - pad) : rHub + pad;
        ctx.fillText(texto, x, 0);
        ctx.restore();
      }

      // Inner ring around sectors
      ctx.save();
      ctx.strokeStyle = 'rgba(18, 10, 12, 0.7)';
      ctx.lineWidth = Math.max(1.5, size * 0.004);
      ctx.beginPath();
      ctx.arc(cx, cy, rSect, 0, TAU);
      ctx.stroke();
      ctx.restore();
    }

    // Central hub base (DOM hub overlays the icon on top)
    const hub = ctx.createRadialGradient(cx - rHub * 0.35, cy - rHub * 0.45, rHub * 0.1, cx, cy, rHub);
    hub.addColorStop(0, '#601825');
    hub.addColorStop(0.7, '#2a0d12');
    hub.addColorStop(1, '#13090b');
    ctx.beginPath();
    ctx.arc(cx, cy, rHub, 0, TAU);
    ctx.fillStyle = hub;
    ctx.fill();
    ctx.lineWidth = Math.max(1.5, size * 0.005);
    ctx.strokeStyle = 'rgba(231, 201, 143, 0.78)';
    ctx.stroke();
  }

  protected async quitarGanador(x: ResultadoSorteo): Promise<void> {
	if (!this.puedeBorrar()) return;
	if (!(await this.confirm.ask({ title: 'Quitar el ganador?', text: 'El nombre desaparece de los ganadores de este sorteo y de la web.', confirm: 'Quitar ganador' }))) return;
	try {
		await this.api.borrarGanador(this.cid(), x.id);
		this.historial.update((h) => (h ? h.filter((y) => y.id !== x.id) : h));
		this.toasts.success("Ganador quitado", "Ha desaparecido de la lista y de la web.");
	} catch (e) {
		this.toasts.error(errText(e, "No se pudo quitar el ganador."));
	}
}

  private mostrarGanador(res: ResultadoSorteo): void {
    if (this.destruido) return;
    this.animando.set(false);
    this.sorteoEnCurso.set(false);
    this.resultado.set(res);
    this.modal.set(true);
    confetti(COLORES_CONFETI, 2400);
  }

  protected cerrarModal(): void {
    this.modal.set(false);
  }

  protected onEscape(): void {
    if (this.modal()) this.cerrarModal();
  }

  protected volverASortear(): void {
    if (!this.puedeSortear() || this.sorteoEnCurso() || this.animando()) return;
    this.modal.set(false);
    void this.realizar();
  }
}

function esteSorteo(datos: Record<string, unknown> | undefined, sid: string): boolean {
  const id = datos?.['sorteoId'];
  return typeof id === 'string' && id === sid;
}
