import { A11yModule } from '@angular/cdk/a11y';
import { ChangeDetectionStrategy, Component, DestroyRef, ElementRef, Injector, afterNextRender, computed, effect, inject, input, output, signal, untracked, viewChild } from '@angular/core';
import { GrAlert, GrBadge, GrButton, GrEmpty, GrIcon, GrSkeleton, confetti } from '@grcup/ui';
import { Auth } from '../../core/auth';
import { Realtime } from '../../core/realtime';
import { errText } from '../../shared/ui';
import { SorteoApi, type ParticipanteSorteo, type ResultadoSorteo } from './sorteo-api';

const DURACION_ANIMACION_MS = 3200;
const COLORES_CONFETI = ['#c42b3e', '#e6606b', '#f4f4f5', '#22c55e', '#f9a8d4'];
const reducido = (): boolean => typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;
const fechaHora = (iso: string): string =>
  new Intl.DateTimeFormat('es-ES', { dateStyle: 'medium', timeStyle: 'short', hour12: false, timeZone: 'Europe/Madrid' }).format(new Date(iso));

/**
 * «Sortear» tab: runs the server-side uniform draw with a vertical slot-machine reel that decelerates onto the winner
 * (instant winner under prefers-reduced-motion), then a winner modal with confetti.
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

        @if (!ps.length) {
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
                <p class="mt-1 text-body-s text-text-tertiary">El ganador se elige en el servidor con aleatoriedad uniforme entre los {{ ps.length }} participantes.</p>
              </div>
              <gr-badge tone="accent">{{ ps.length }} {{ ps.length === 1 ? 'participante' : 'participantes' }}</gr-badge>
            </div>

            <div class="relative overflow-hidden rounded-lg border border-line-strong bg-gradient-to-b from-[#1c1416] to-[#120d0e] shadow-[inset_0_0_40px_rgb(0_0_0/0.65)]">
              <div class="pointer-events-none absolute inset-x-0 top-0 z-10 h-6 bg-gradient-to-b from-[#1c1416] to-transparent" aria-hidden="true"></div>
              <div class="pointer-events-none absolute inset-x-0 bottom-0 z-10 h-6 bg-gradient-to-t from-[#120d0e] to-transparent" aria-hidden="true"></div>
              <div class="pointer-events-none absolute inset-x-0 top-1/2 z-10 h-0.5 -translate-y-1/2 bg-accent/70" aria-hidden="true"></div>
              <div #ventana class="relative mx-auto flex h-[88px] max-w-[560px] items-center justify-center overflow-hidden px-3 sm:h-[108px]">
                @if (animando() && tira().length) {
                  <div #tiraEl data-tira class="flex w-full flex-col will-change-transform" aria-hidden="true">
                    @for (n of tira(); track $index) {
                      <div class="flex h-[88px] shrink-0 items-center justify-center px-2 text-center sm:h-[108px]">
                        <span class="line-clamp-2 break-words font-display text-[28px] leading-tight uppercase tracking-wide text-text-primary sm:text-[36px]">{{ n }}</span>
                      </div>
                    }
                  </div>
                } @else {
                  <div class="flex flex-col items-center gap-1 px-2 text-center">
                    <span class="break-words font-display text-[28px] leading-tight uppercase tracking-wide text-text-primary sm:text-[36px]">{{ nombreVisible() }}</span>
                    <span class="text-body-xs text-text-tertiary">{{ textoEstado() }}</span>
                  </div>
                }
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
          <h2 class="text-ui-h5">Historial de sorteos</h2>
          @if (!hs.length) {
            <gr-empty icon="gift" title="Aún no se ha realizado ningún sorteo" class="mt-2" />
          } @else {
            <ul class="mt-4 flex flex-col divide-y divide-line-subtle">
              @for (x of hs; track x.id) {
                <li class="flex flex-col gap-1 py-3 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
                  <div class="min-w-0">
                    <p class="break-words text-label-m text-text-primary">{{ x.participanteNombre }}</p>
                    <p class="text-body-xs text-text-tertiary">Entre {{ x.total }} {{ x.total === 1 ? 'participante' : 'participantes' }} · {{ x.actor }}</p>
                  </div>
                  <p class="shrink-0 text-body-xs text-text-tertiary">{{ fechaHora(x.createdAt) }}</p>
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
          <div class="flex w-full max-w-lg flex-col items-center gap-4 rounded-xl border border-line-strong bg-bg-card p-6 text-center shadow-card sm:p-8"
            role="dialog" aria-modal="true" aria-labelledby="sorteo-ganador-titulo" cdkTrapFocus [cdkTrapFocusAutoCapture]="true" (click)="$event.stopPropagation()">
            <span class="flex size-14 items-center justify-center rounded-full bg-accent/15 text-accent-text"><gr-icon name="trophy" [size]="28" /></span>
            <div class="flex flex-col gap-1">
              <p class="text-label-s uppercase tracking-wide text-text-tertiary">Ganador del sorteo</p>
              <h2 id="sorteo-ganador-titulo" class="break-words font-display text-[34px] leading-[1.05] uppercase text-text-primary sm:text-[46px]">{{ r.participanteNombre }}</h2>
            </div>
            <p class="text-body-s text-text-secondary">Elegido entre {{ r.total }} {{ r.total === 1 ? 'participante' : 'participantes' }} · {{ fechaHora(r.createdAt) }}</p>
            <div class="mt-2 flex w-full flex-col gap-2 sm:flex-row sm:justify-center">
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
  readonly irParticipantes = output<void>();

  private readonly api = inject(SorteoApi);
  private readonly auth = inject(Auth);
  private readonly realtime = inject(Realtime);
  private readonly injector = inject(Injector);
  private readonly ventanaEl = viewChild<ElementRef<HTMLDivElement>>('ventana');
  private readonly tiraEl = viewChild<ElementRef<HTMLDivElement>>('tiraEl');

  protected readonly participantes = signal<ParticipanteSorteo[] | null | undefined>(undefined);
  protected readonly historial = signal<ResultadoSorteo[] | null | undefined>(undefined);
  protected readonly sorteoEnCurso = signal(false);
  protected readonly animando = signal(false);
  protected readonly tira = signal<string[]>([]);
  protected readonly resultado = signal<ResultadoSorteo | null>(null);
  protected readonly modal = signal(false);
  protected readonly errorSorteo = signal<string | null>(null);
  protected readonly puedeSortear = computed(() => this.auth.can(this.cid(), 'sorteo.sortear'));

  protected readonly ultimo = computed(() => this.historial()?.[0] ?? null);
  protected readonly nombreVisible = computed(() => {
    const r = this.resultado();
    if (this.modal() && r) return r.participanteNombre;
    return this.ultimo()?.participanteNombre ?? r?.participanteNombre ?? '¿Quién ganará?';
  });
  protected readonly textoEstado = computed(() => {
    if (this.sorteoEnCurso() && !this.animando()) return 'Eligiendo ganador…';
    return this.ultimo() || this.resultado() ? 'Último ganador' : 'Listo para sortear';
  });
  protected readonly anuncio = computed(() => {
    const r = this.resultado();
    return r && !this.animando() ? `Ha ganado ${r.participanteNombre}, elegido entre ${r.total} participantes.` : '';
  });
  protected readonly fechaHora = fechaHora;

  private destruido = false;
  private anim: Animation | null = null;
  private timer: ReturnType<typeof setTimeout> | undefined;

  constructor() {
    effect(() => {
      if (!this.cid()) return;
      untracked(() => void this.cargar());
    });
    const sub = this.realtime.events.subscribe((e) => {
      if (e.tipo === 'sorteo.participantes_actualizados' || e.tipo === 'sorteo.realizado') this.programarRefresco();
    });
    const resync = this.realtime.resync.subscribe(() => this.programarRefresco());
    inject(DestroyRef).onDestroy(() => {
      this.destruido = true;
      clearTimeout(this.timer);
      this.anim?.cancel();
      sub.unsubscribe();
      resync.unsubscribe();
    });
  }

  protected async cargar(silencioso = false): Promise<void> {
    const cid = this.cid();
    if (!cid) return;
    if (!silencioso) {
      this.participantes.set(undefined);
      this.historial.set(undefined);
    }
    try {
      const [ps, hs] = await Promise.all([this.api.participantes(cid), this.api.historial(cid)]);
      if (cid !== this.cid()) return;
      this.participantes.set(ps);
      this.historial.set(hs);
    } catch {
      if (!silencioso && cid === this.cid()) {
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
    const nombres = (this.participantes() ?? []).map((p) => p.nombre);
    if (!cid || !nombres.length) return;
    this.modal.set(false);
    this.resultado.set(null);
    this.errorSorteo.set(null);
    this.tira.set([]);
    this.sorteoEnCurso.set(true);
    let res: ResultadoSorteo;
    try {
      res = await this.api.realizarSorteo(cid);
    } catch (e) {
      this.sorteoEnCurso.set(false);
      this.errorSorteo.set(errText(e, 'No se pudo realizar el sorteo.'));
      return;
    }
    if (this.destruido) return;
    this.historial.update((h) => (h ? [res, ...h.filter((x) => x.id !== res.id)].slice(0, 100) : h));
    if (reducido()) {
      this.tira.set([res.participanteNombre]);
      this.mostrarGanador(res);
      return;
    }
    await this.animarHasta(res, nombres);
    if (this.destruido) return;
    this.mostrarGanador(res);
  }

  private construirTira(nombres: string[], ganador: string): string[] {
    let muestra = nombres.filter((n) => n !== ganador);
    if (muestra.length > 11) {
      const paso = muestra.length / 11;
      muestra = Array.from({ length: 11 }, (_, i) => muestra[Math.floor(i * paso)]);
    }
    if (!muestra.length) muestra = [ganador];
    const salida: string[] = [];
    for (let vuelta = 0; vuelta < 6; vuelta++) {
      for (let i = 0; i < muestra.length; i++) salida.push(muestra[(i + vuelta) % muestra.length]);
    }
    salida.push(ganador);
    return salida;
  }

  private animarHasta(res: ResultadoSorteo, nombres: string[]): Promise<void> {
    const tira = this.construirTira(nombres, res.participanteNombre);
    this.tira.set(tira);
    this.animando.set(true);
    return new Promise<void>((resolve) => {
      afterNextRender(
        () => {
          if (this.destruido) return resolve();
          const ventana = this.ventanaEl()?.nativeElement;
          if (!ventana) return resolve();
          const el = ventana.querySelector<HTMLElement>('[data-tira]') ?? this.tiraEl()?.nativeElement;
          if (!el) return resolve();
          const alto = ventana.clientHeight || (typeof window !== 'undefined' && window.innerWidth >= 640 ? 108 : 88);
          const distancia = Math.max(0, (tira.length - 1) * alto);
          this.anim = el.animate(
            [{ transform: 'translateY(0)' }, { transform: `translateY(-${distancia}px)` }],
            { duration: DURACION_ANIMACION_MS, easing: 'cubic-bezier(0.12, 0.78, 0.1, 1)', fill: 'forwards' },
          );
          this.anim.finished.then(() => resolve(), () => resolve());
        },
        { injector: this.injector },
      );
    });
  }

  private mostrarGanador(res: ResultadoSorteo): void {
    this.animando.set(false);
    this.sorteoEnCurso.set(false);
    this.resultado.set(res);
    this.modal.set(true);
    confetti(COLORES_CONFETI, 4200);
  }

  protected cerrarModal(): void {
    this.modal.set(false);
  }

  protected onEscape(): void {
    if (this.modal()) this.cerrarModal();
  }

  protected volverASortear(): void {
    if (!this.puedeSortear() || this.sorteoEnCurso()) return;
    this.modal.set(false);
    void this.realizar();
  }
}
