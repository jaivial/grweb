import { isPlatformBrowser } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, PLATFORM_ID, PendingTasks, TransferState, computed, inject, input, makeStateKey } from '@angular/core';
import { Router, RouterLink, RouterOutlet } from '@angular/router';
import { GrButton, GrIcon, GrSkeleton } from '@grcup/ui';
import { FanSession } from '../core/fan';
import { I18n, LocPipe } from '../core/i18n';
import { JuegosEnVivo, JuegosEstado } from '../core/juegos';
import { Seo } from '../core/seo';
import { Page } from '../layout/page';

const T = {
  es: {
    titulo: 'GRS Porra y GRS Fantasy', eyebrow: 'Juegos del directo', cerrados: 'Los juegos todavía no están abiertos',
    texto: 'La porra y el fantasy se abren muy pronto. Esta página se actualiza sola: cuando abran, podrás jugar aquí mismo sin recargar.',
    directo: 'Ir al directo', como: 'Cómo se juega', nunca: 'Monedas de juego: nunca se compran con dinero.',
    entraTitulo: 'Inicia sesión para jugar', entraTexto: 'La porra y el GRS Fantasy son para cuentas del directo. Entra como atleta o como público para ver los mercados y jugar con tus monedas.',
    entrar: 'Iniciar sesión',
    seoPorra: 'Porra · GRS Cup', seoPorraDesc: 'Haz tu porra con monedas de juego en la GRS Cup: elige atleta en cada mercado y sigue en vivo a los más apostados.',
    seoJuego: 'Juegos · GRS Cup', seoJuegoDesc: 'Porra y GRS Fantasy de la GRS Cup: juegos con monedas virtuales para las cuentas del directo.',
  },
  en: {
    titulo: 'GRS Pool and GRS Fantasy', eyebrow: 'Live games', cerrados: 'The games are not open yet',
    texto: 'The pool and the fantasy open very soon. This page updates by itself: once they open you can play right here, no reload needed.',
    directo: 'Go to the live stream', como: 'How to play', nunca: 'Game coins: never bought with money.',
    entraTitulo: 'Sign in to play', entraTexto: 'The pool and GRS Fantasy are for live-stream accounts. Sign in as an athlete or as a spectator to see the markets and play with your coins.',
    entrar: 'Sign in',
    seoPorra: 'Betting pool · GRS Cup', seoPorraDesc: 'Make your pick with game coins at the GRS Cup: choose an athlete in each market and follow the most backed ones live.',
    seoJuego: 'Games · GRS Cup', seoJuegoDesc: 'GRS Cup pool and GRS Fantasy: games with virtual coins for live-stream accounts.',
  },
};

/** Aviso de «los juegos aún no están abiertos» (interruptor «Activar juegos» del backoffice apagado). */
@Component({
  selector: 'gr-juegos-cerrados',
  imports: [RouterLink, LocPipe, GrButton, GrIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'block', role: 'status' },
  template: `
    <div class="relative mx-auto flex flex-col items-center gap-4 overflow-hidden rounded-xl border border-line-subtle bg-bg-card text-center"
      [class]="compacto() ? 'px-4 py-6' : 'max-w-[640px] px-6 py-12 md:px-12 md:py-16'">
      <div class="pointer-events-none absolute -top-24 left-1/2 size-[320px] -translate-x-1/2 rounded-full bg-[radial-gradient(closest-side,rgb(110_20_32/0.5),transparent)]" aria-hidden="true"></div>
      <span class="relative flex size-14 items-center justify-center rounded-full border border-accent/40 bg-accent-deep/30 text-accent-text"><gr-icon name="hourglass" [size]="26" /></span>
      <h2 class="relative text-balance" [class]="compacto() ? 'text-ui-h5' : 'text-ui-h3 md:text-ui-h2'">{{ t().cerrados }}</h2>
      <p class="relative max-w-[46ch] text-body-s text-text-secondary md:text-body-m">{{ t().texto }}</p>
      @if (!compacto()) {
        <div class="relative mt-2 flex flex-wrap justify-center gap-3">
          <a grButton variant="primary" icon="radio" [routerLink]="'/en-directo' | loc">{{ t().directo }}</a>
          <a grButton icon="help" [routerLink]="'/fantasy/como-se-juega' | loc">{{ t().como }}</a>
        </div>
      }
      <p class="relative flex items-center gap-1.5 text-body-xs text-text-tertiary"><gr-icon name="lock" [size]="12" class="shrink-0" />{{ t().nunca }}</p>
    </div>
  `,
})
export class JuegosCerrados {
  /** Versión para la pestaña porra de /en-directo (sin botones). */
  readonly compacto = input(false);
  protected readonly t = inject(I18n).dict(T);

  constructor() {
    // while the notice is on screen the live stream stays open: juegos.estado swaps it for the games at once
    if (isPlatformBrowser(inject(PLATFORM_ID))) {
      const vivo = inject(JuegosEnVivo);
      vivo.conectar();
      inject(DestroyRef).onDestroy(() => vivo.desconectar());
    }
  }
}

/**
 * Puerta de /porra y /fantasy: con «Activar juegos» apagado enseña el aviso en lugar de la página (el aviso mantiene
 * abierta la conexión en vivo para pasar a los juegos en cuanto el backoffice los active). Con los juegos abiertos,
 * sin sesión de directo solo se ve la llamada a iniciar sesión (abre el modal de acceso: atleta o público).
 */
@Component({
  selector: 'gr-juegos-puerta',
  imports: [RouterOutlet, Page, JuegosCerrados, GrButton, GrIcon, GrSkeleton],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (aviso()) {
      <gr-page [title]="t().titulo" [eyebrow]="t().eyebrow" [centrado]="true">
        <gr-juegos-cerrados />
      </gr-page>
    } @else if (!fan.cargada()) {
      <gr-page [title]="t().titulo" [centrado]="true"><gr-skeleton class="mx-auto block h-72 w-full max-w-[640px] rounded-xl" /></gr-page>
    } @else if (!fan.conSesion()) {
      <gr-page [title]="t().titulo" [eyebrow]="t().eyebrow" [centrado]="true">
        <div class="mx-auto flex max-w-[640px] flex-col items-center gap-4 rounded-xl border border-line-subtle bg-bg-card px-6 py-12 text-center md:px-12" data-ui="juegos-sin-sesion">
          <span class="flex size-14 items-center justify-center rounded-full border border-accent/40 bg-accent-deep/30 text-accent-text"><gr-icon name="user" [size]="26" /></span>
          <h2 class="text-ui-h3 text-balance">{{ t().entraTitulo }}</h2>
          <p class="max-w-[46ch] text-body-s text-text-secondary md:text-body-m">{{ t().entraTexto }}</p>
          <button type="button" grButton variant="primary" size="l" (click)="entrar()">{{ t().entrar }}</button>
          <p class="flex items-center gap-1.5 text-body-xs text-text-tertiary"><gr-icon name="lock" [size]="12" class="shrink-0" />{{ t().nunca }}</p>
        </div>
      </gr-page>
    } @else {
      <router-outlet />
    }
  `,
})
export class JuegosPuerta {
  protected readonly estado = inject(JuegosEstado);
  protected readonly t = inject(I18n).dict(T);
  protected readonly fan = inject(FanSession);
  private readonly router = inject(Router);
  private readonly vivo = inject(JuegosEnVivo);
  /** What the server rendered, until the browser has its own config (hydration sees the same branch). */
  private readonly inicial: boolean;
  protected readonly aviso = computed(() => (this.estado.config() || this.vivo.activo() !== null ? this.estado.cerrados() : this.inicial));

  constructor() {
    // A crawler never has a session, so the gate is what it sees: without this the page kept the home title and no
    // canonical (Search Console: «duplicate without canonical»). /porra is the public landing of the game; the other
    // screens behind the gate are personal (my bets, my team, a league…) and stay out of the index.
    const seo = inject(Seo);
    const ruta = this.router.url.split(/[?#]/)[0].replace(/^\/en(?=\/|$)/, '') || '/';
    if (ruta === '/porra') seo.set({ title: this.t().seoPorra, description: this.t().seoPorraDesc, path: '/porra' });
    else seo.set({ title: this.t().seoJuego, description: this.t().seoJuegoDesc, path: ruta, robots: 'noindex, follow' });
    // the server renders the right side (SSR waits for the config) and hands it over; the browser always re-reads it
    const browser = isPlatformBrowser(inject(PLATFORM_ID));
    const ts = inject(TransferState);
    this.inicial = ts.get(CERRADOS, false);
    void inject(PendingTasks).run(async () => {
      await this.estado.cargarConfig(browser);
      if (!browser) ts.set(CERRADOS, this.estado.cerrados());
    });
    // sin sesión, el modal de acceso se abre solo al llegar (una vez); el botón lo vuelve a abrir
    if (browser) void this.fan.cargar().then((yo) => !yo && !this.aviso() && this.entrar());
  }

  /** Abre el modal de acceso (atleta o público) y vuelve a esta misma página tras entrar. */
  protected entrar(): void {
    const url = this.router.url;
    this.fan.abrirAcceso(url.includes('/fantasy') ? 'fantasy' : 'porra', url);
  }
}

const CERRADOS = makeStateKey<boolean>('juegos-cerrados');
