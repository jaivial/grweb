import { ChangeDetectionStrategy, Component, DestroyRef, ElementRef, PLATFORM_ID, PendingTasks, computed, effect, inject, signal, untracked, viewChild } from '@angular/core';
import { DOCUMENT, NgTemplateOutlet, isPlatformBrowser } from '@angular/common';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { GrButton, GrIcon, GrSheet, GrSkeleton, GrToasts } from '@grcup/ui';
import { ComparadorApi, type Lado, type ParComparador } from '../../core/comparador';
import { esNoEncontrado } from '../../core/competition';
import { I18n, LocPipe } from '../../core/i18n';
import { JuegosEnVivo } from '../../core/juegos';
import { Seo } from '../../core/seo';
import { Footer, Navbar } from '../../layout/layout';
import { FxTormenta } from './fx-tormenta';
import { CompPanel, SIN_FILTROS, type FiltrosLado } from './panel';
import { CompCabecera, CompTablaVs, CompVs } from './piezas';
import { CompSelector } from './selector';

const T = {
  es: {
    eyebrow: 'GR Cup 2026 · Comparador', h1: 'Cara a cara', entradilla: 'Compara las mejores marcas de dos atletas de la GR Cup. Solo aparecen quienes las han completado en su perfil.',
    entradillaM: 'Solo aparecen atletas con sus marcas completadas.', cambiar: (l: string) => 'Cambiar ' + l, elegirT: (l: string) => 'Elegir atleta ' + l,
    buscar: 'Busca por nombre o club…', borrar: 'Borrar búsqueda', filtros: 'Filtros y lista', cerrar: 'Cerrar',
    avisoT: '¿No apareces en el comparador?', avisoD: 'Solo listamos atletas con sus mejores marcas (sentadilla, banca y muerto) en el perfil. Complétalas en tu área de atleta y aparecerás al momento.',
    completar: 'Completar mis marcas', porQue: '¿Por qué no aparezco?',
    modalT: 'Así apareces en el comparador', modalD: 'Necesitas tres cosas en tu perfil de atleta: perfil público visible, «Mostrar marcas» activado y tus mejores marcas de sentadilla, banca y peso muerto. La foto es opcional: se muestra en blanco y negro solo si autorizas tu imagen; si no, verás tus iniciales.',
    ahoraNo: 'Ahora no', irArea: 'Ir a mi área de atleta', vacioT: 'Aún no hay dos atletas con marcas', vacioD: 'En cuanto haya dos atletas con sus marcas completas podrás compararlos aquí.',
    falloT: 'No hemos podido cargar el comparador', reintentar: 'Reintentar', oculto: 'Ese atleta ya no está en el comparador', ocultoD: 'Ha ocultado sus marcas o su perfil. Te mostramos otro rival.',
    seoT: 'Comparador de atletas · GRS Cup 2', seoD: 'Compara cara a cara las mejores marcas (sentadilla, banca, muerto, total y puntos GL) de los atletas de la GRS Cup 2.',
  },
  en: {
    eyebrow: 'GR Cup 2026 · Comparison', h1: 'Head to head', entradilla: 'Compare the best lifts of two GR Cup athletes. Only those who have filled them in on their profile appear.',
    entradillaM: 'Only athletes with their lifts filled in appear.', cambiar: (l: string) => 'Change ' + l, elegirT: (l: string) => 'Pick athlete ' + l,
    buscar: 'Search by name or club…', borrar: 'Clear search', filtros: 'Filters and list', cerrar: 'Close',
    avisoT: 'Not in the comparison?', avisoD: 'We only list athletes with their best lifts (squat, bench and deadlift) on their profile. Fill them in on your athlete area and you will appear right away.',
    completar: 'Complete my lifts', porQue: 'Why am I not listed?',
    modalT: 'How to appear in the comparison', modalD: 'Your athlete profile needs three things: a visible public profile, «Show lifts» on and your best squat, bench press and deadlift. The photo is optional: it is shown in black and white only if you authorise your image; otherwise your initials are shown.',
    ahoraNo: 'Not now', irArea: 'Go to my athlete area', vacioT: 'There are not two athletes with lifts yet', vacioD: 'As soon as two athletes have their lifts filled in you will be able to compare them here.',
    falloT: 'We could not load the comparison', reintentar: 'Try again', oculto: 'That athlete is no longer in the comparison', ocultoD: 'They hid their lifts or profile. Here is another rival.',
    seoT: 'Athlete comparison · GRS Cup 2', seoD: 'Compare head to head the best lifts (squat, bench, deadlift, total and GL points) of the GRS Cup 2 athletes.',
  },
};

/** /comparador?a=:slug&b=:slug (Figma «Web · /comparador · Desktop | Tablet | Móvil»). The URL is the source of truth. */
@Component({
  selector: 'gr-comparador-page',
  imports: [NgTemplateOutlet, RouterLink, LocPipe, GrButton, GrIcon, GrSheet, GrSkeleton, Navbar, Footer, FxTormenta, CompPanel, CompCabecera, CompTablaVs, CompVs, CompSelector],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:keydown.escape)': 'cerrarModal()' },
  template: `
    @let t = tx();
    @let p = par();
    <gr-navbar />
    <main class="relative z-10 overflow-x-clip">
      <!-- FX / Tormenta: fixed-background section pattern (sticky inside an absolute layer as tall as main), so it never covers the footer -->
      <div class="pointer-events-none absolute inset-0 -z-10 overflow-hidden" aria-hidden="true"><div class="sticky top-0 h-dvh"><gr-fx-tormenta [relampago]="rayo()" /></div></div>
      <div class="mx-auto flex max-w-[1440px] flex-col px-4 pt-[100px] pb-16 md:px-8 md:pt-[128px] md:pb-24 xl:px-16">
        <header class="flex flex-col items-center gap-1 text-center md:gap-2">
          <p class="text-mono-xs tracking-[0.14em] text-accent-text">{{ t.eyebrow }}</p>
          <h1 class="text-display-m [text-shadow:0_0_30px_rgb(196_43_62/0.45)] md:text-display-l xl:text-display-xl">{{ t.h1 }}</h1>
          <p class="text-body-xs text-text-secondary md:hidden">{{ t.entradillaM }}</p>
          <p class="hidden max-w-[560px] text-body-s text-text-secondary md:block xl:max-w-none xl:text-body-m">{{ t.entradilla }}</p>
        </header>

        @if (estado() === 'fallo') {
          <div class="mx-auto mt-12 flex flex-col items-center gap-3 text-center">
            <p class="text-h4">{{ t.falloT }}</p>
            <button grButton variant="outline" (click)="cargar(a(), b())">{{ t.reintentar }}</button>
          </div>
        } @else if (estado() === 'vacio') {
          <div class="mx-auto mt-12 flex max-w-[520px] flex-col items-center gap-2 text-center">
            <p class="text-h4">{{ t.vacioT }}</p><p class="text-body-s text-text-tertiary">{{ t.vacioD }}</p>
          </div>
        } @else {
          <!-- Selector atleta A | B (desktop · tablet) -->
          <div class="mt-8 hidden justify-between gap-6 md:flex">
            @for (l of lados; track l) {
              <gr-comp-selector class="max-w-[340px] xl:max-w-[420px]" [lado]="l" [actual]="slug(l)" [rival]="slug(otro(l))" [filtrosAbiertos]="panel() === l && !panelSaliendo()" [nFiltros]="nFiltros(l)"
                (elegir)="elegir(l, $event)" (filtros)="alternarPanel(l)" />
            }
          </div>
          <!-- Comparador / Panel filtros: height 0→auto + opacity, 260 ms -->
          @if (panel(); as l) {
            <div class="mt-6 hidden grid transition-[grid-template-rows,opacity,margin] duration-[260ms] ease-[cubic-bezier(.22,1,.36,1)] starting:grid-rows-[0fr] starting:mt-0 starting:opacity-0 md:grid"
              [class.grid-rows-[1fr]]="!panelSaliendo()" [class.grid-rows-[0fr]]="panelSaliendo()" [class.mt-0]="panelSaliendo()" [class.opacity-0]="panelSaliendo()"
              [class.pointer-events-none]="panelSaliendo()" [attr.aria-hidden]="panelSaliendo() || null" [attr.inert]="panelSaliendo() ? '' : null">
              <div class="min-h-0 overflow-hidden">
                <gr-comp-panel class="mx-auto max-w-[1136px] rounded-[20px] border border-line-strong bg-bg-surface py-6 shadow-[0_24px_60px_rgb(0_0_0/0.55)] xl:px-8" [lado]="l" [actual]="slug(l)" [rival]="slug(otro(l))"
                  [filtros]="filtrosDe(l)" (filtrosChange)="ponerFiltros(l, $event)" (elegir)="elegir(l, $event)" (cerrar)="cerrarPanel()">
                  <ng-container *ngTemplateOutlet="aviso" />
                </gr-comp-panel>
              </div>
            </div>
          }

          <!-- Cara a cara -->
          <section class="relative mt-8 md:mt-10" [attr.aria-busy]="!p">
            <div class="relative flex items-start justify-between">
              @for (l of lados; track l; let i = $index) {
                <div class="flex flex-col items-center gap-2.5" [class.xl:order-3]="i === 1">
                  @if (p) { <gr-comp-cabecera [atleta]="l === 'a' ? p.a : p.b" [lado]="l" /> }
                  @else { <gr-skeleton class="h-[200px] w-[156px] rounded-lg md:h-[320px] md:w-[248px] xl:h-[440px] xl:w-[340px]" /> }
                  <button grButton variant="outline" class="w-[156px] md:hidden" (click)="abrirHoja(l)">{{ t.cambiar(l.toUpperCase()) }}</button>
                </div>
              }
              @if (p) {
                <div class="order-2 mt-[70px] hidden min-w-0 flex-1 px-4 xl:block xl:max-w-[600px]"><gr-comp-tabla-vs [par]="p" /></div>
              }
              <div class="absolute top-16 left-1/2 z-10 -translate-x-1/2 md:top-[124px] xl:hidden"><gr-comp-vs [grande]="false" /></div>
            </div>
            @if (p) { <div class="mx-auto mt-4 flex justify-center md:mt-6 xl:hidden"><gr-comp-tabla-vs [par]="p" [vs]="false" /></div> }
          </section>

          <div class="mt-10 md:mt-16 xl:mx-auto xl:w-full xl:max-w-[1136px]"><ng-container *ngTemplateOutlet="aviso" /></div>
        }
      </div>
    </main>
    <gr-footer />

    <ng-template #aviso>
      <!-- Comparador / Aviso marcas -->
      <aside class="flex flex-col gap-4 rounded-[20px] border border-line-accent bg-[linear-gradient(90deg,rgb(110_20_32/0.55),#1b1718_60%)] p-5 shadow-[0_0_40px_rgb(196_43_62/0.18)] md:p-7 xl:flex-row xl:items-center xl:gap-6">
        <span class="flex size-12 shrink-0 items-center justify-center rounded-full bg-accent"><gr-icon name="trophy" [size]="22" /></span>
        <div class="flex flex-1 flex-col gap-1.5">
          <h2 class="text-display-xs xl:text-display-s">{{ t.avisoT }}</h2>
          <p class="max-w-[620px] text-body-s text-text-secondary">{{ t.avisoD }}</p>
        </div>
        <div class="flex flex-col gap-3 md:flex-row md:items-center">
          <a grButton variant="primary" [routerLink]="'/area-atleta' | loc" [queryParams]="{ vista: 'perfil' }">{{ t.completar }}</a>
          <button grButton variant="outline" (click)="abrirModal($event)">{{ t.porQue }}</button>
        </div>
      </aside>
    </ng-template>

    <!-- Hoja selector móvil -->
    <gr-sheet [abierto]="!!hoja()" [titulo]="t.elegirT((hoja() ?? 'a').toUpperCase())" [cerrarTxt]="t.cerrar" (cerrar)="hoja.set(null)">
      @if (hoja(); as l) {
        <div class="flex flex-col gap-3.5">
          <label class="relative">
            <span class="sr-only">{{ t.buscar }}</span>
            <gr-icon name="search" [size]="18" class="absolute top-1/2 left-3 -translate-y-1/2 text-text-tertiary" />
            <input type="search" [placeholder]="t.buscar" [value]="qHoja()" (input)="qHoja.set($any($event.target).value)"
              class="h-12 w-full rounded-md border border-line-strong bg-bg-field pr-11 pl-10 text-body-m placeholder:text-text-muted focus:border-accent-text focus:outline-none [&::-webkit-search-cancel-button]:hidden" />
            @if (qHoja()) { <button type="button" (click)="qHoja.set('')" [attr.aria-label]="t.borrar" class="absolute top-1/2 right-2.5 flex size-7 -translate-y-1/2 items-center justify-center rounded-full bg-white/10 text-text-tertiary"><gr-icon name="x" [size]="14" /></button> }
          </label>
          <button type="button" (click)="filtrosHoja.set(!filtrosHoja())" [attr.aria-expanded]="filtrosHoja()"
            class="inline-flex h-11 w-fit items-center gap-2 rounded-pill border px-3.5 text-label-s" [class]="filtrosHoja() ? 'border-accent bg-bg-raised' : 'border-line-strong bg-bg-card'">
            <gr-icon name="sliders" [size]="16" />{{ t.filtros }}
            @if (nFiltros(l)) { <span class="rounded-pill bg-accent px-1.5 text-label-xs text-white">{{ nFiltros(l) }}</span> }
            <gr-icon name="chevron-down" [size]="16" class="transition-transform" [class.rotate-180]="filtrosHoja()" />
          </button>
          <gr-comp-panel modo="tarjetas" [verFiltros]="filtrosHoja()" [q]="qHoja()" [lado]="l" [actual]="slug(l)" [rival]="slug(otro(l))"
            [filtros]="filtrosDe(l)" (filtrosChange)="ponerFiltros(l, $event)" (elegir)="elegir(l, $event)">
            <ng-container *ngTemplateOutlet="aviso" />
          </gr-comp-panel>
        </div>
      }
    </gr-sheet>

    @if (modal()) {
      <div class="fixed inset-0 z-[70] flex items-center justify-center p-4">
        <button type="button" tabindex="-1" class="absolute inset-0 bg-bg-deep/80 backdrop-blur-[8px]" [attr.aria-label]="t.ahoraNo" (click)="cerrarModal()"></button>
        <div #dialogo role="dialog" aria-modal="true" aria-labelledby="comp-modal-t" tabindex="-1"
          class="relative flex w-full max-w-[440px] flex-col gap-4 rounded-2xl border border-line-strong bg-bg-raised p-6 shadow-card outline-none transition-[opacity,scale] duration-200 starting:scale-95 starting:opacity-0">
          <div class="flex items-start gap-3">
            <h2 id="comp-modal-t" class="flex-1 text-h4">{{ t.modalT }}</h2>
            <button type="button" (click)="cerrarModal()" [attr.aria-label]="t.ahoraNo" class="-m-2 flex size-11 items-center justify-center text-text-secondary hover:text-text-primary"><gr-icon name="x" [size]="18" /></button>
          </div>
          <p class="text-body-s text-text-secondary">{{ t.modalD }}</p>
          <div class="flex flex-wrap justify-end gap-3">
            <button grButton variant="outline" (click)="cerrarModal()">{{ t.ahoraNo }}</button>
            <a grButton variant="primary" [routerLink]="'/area-atleta' | loc" [queryParams]="{ vista: 'perfil' }" (click)="modal.set(false)">{{ t.irArea }}</a>
          </div>
        </div>
      </div>
    }
  `,
})
export class ComparadorPage {
  protected readonly tx = inject(I18n).dict(T);
  private readonly api = inject(ComparadorApi);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly toasts = inject(GrToasts);
  private readonly vivo = inject(JuegosEnVivo);
  private readonly browser = isPlatformBrowser(inject(PLATFORM_ID));
  protected readonly lados: Lado[] = ['a', 'b'];
  private readonly qp = toSignal(this.route.queryParamMap, { requireSync: true });
  protected readonly a = computed(() => this.qp().get('a') ?? '');
  protected readonly b = computed(() => this.qp().get('b') ?? '');
  protected readonly par = signal<ParComparador | null>(null);
  protected readonly estado = signal<'ok' | 'vacio' | 'fallo'>('ok');
  protected readonly panel = signal<Lado | null>(null);
  /** The open panel is collapsing (260 ms) before it leaves the DOM. */
  protected readonly panelSaliendo = signal(false);
  protected readonly hoja = signal<Lado | null>(null);
  protected readonly qHoja = signal('');
  protected readonly filtrosHoja = signal(false);
  protected readonly modal = signal(false);
  protected readonly rayo = signal(0);
  private readonly filtros = signal<Record<Lado, FiltrosLado>>({ a: SIN_FILTROS, b: SIN_FILTROS });
  private readonly dialogo = viewChild<ElementRef<HTMLElement>>('dialogo');
  private cierrePanel: ReturnType<typeof setTimeout> | undefined;
  private seq = 0;
  /** «a|b» of the pair on screen. */
  private cargado = '';

  constructor() {
    const tasks = inject(PendingTasks);
    const seo = inject(Seo);
    effect(() => seo.set({ title: this.tx().seoT, description: this.tx().seoD, path: '/comparador' }));
    effect(() => {
      const a = this.a();
      const b = this.b();
      untracked(() => {
        // after the first load the URL is rewritten with the default pair: that is the pair already on screen
        if (a + '|' + b !== this.cargado) void tasks.run(() => this.cargar(a, b));
      });
    });
    inject(DestroyRef).onDestroy(() => clearTimeout(this.cierrePanel));
    if (this.browser) {
      // Esc with the modal open (also over the mobile sheet) closes only the modal: a capture listener on the document
      // runs before every bubble listener of the page and stops the event there.
      const esc = (e: KeyboardEvent) => {
        if (this.modal() && e.key === 'Escape') {
          e.stopImmediatePropagation();
          this.cerrarModal();
        }
      };
      const doc = inject(DOCUMENT);
      doc.addEventListener('keydown', esc, true);
      inject(DestroyRef).onDestroy(() => doc.removeEventListener('keydown', esc, true));
      this.vivo.conectar();
      inject(DestroyRef).onDestroy(() => this.vivo.desconectar());
      let v0 = this.vivo.versionComparador();
      effect(() => {
        const v = this.vivo.versionComparador();
        if (v !== v0) { v0 = v; untracked(() => void this.cargar(this.a(), this.b(), true)); }
      });
    }
  }

  async cargar(a: string, b: string, fresca = false): Promise<void> {
    const n = ++this.seq;
    try {
      const p = await this.api.par(a, b, fresca);
      if (n !== this.seq) return;
      this.par.set(p);
      this.cargado = p.a.slug + '|' + p.b.slug;
      this.estado.set('ok');
      // fill the URL with the default pair so it can be shared
      if (this.browser && (p.a.slug !== a || p.b.slug !== b)) {
        void this.router.navigate([], { queryParams: { a: p.a.slug, b: p.b.slug }, replaceUrl: true });
      }
    } catch (e) {
      if (n !== this.seq) return;
      if (esNoEncontrado(e) && (a || b)) {
        // one of the two hid their lifts or profile: show a new rival
        if (this.browser) this.toasts.show({ tone: 'info', title: this.tx().oculto, text: this.tx().ocultoD });
        return this.cargar('', '');
      }
      // a failed live refresh keeps the pair on screen: only the first load shows the error / empty state
      if (!this.par()) this.estado.set(esNoEncontrado(e) ? 'vacio' : 'fallo');
    }
  }

  protected slug(l: Lado): string {
    const p = this.par();
    return p ? p[l].slug : l === 'a' ? this.a() : this.b();
  }
  protected otro(l: Lado): Lado { return l === 'a' ? 'b' : 'a'; }
  protected filtrosDe(l: Lado): FiltrosLado { return this.filtros()[l]; }
  protected ponerFiltros(l: Lado, f: FiltrosLado): void { this.filtros.update((x) => ({ ...x, [l]: f })); }
  protected nFiltros(l: Lado): number { const f = this.filtros()[l]; return [f.nivel, f.sexo, f.categoria].filter(Boolean).length; }

  protected alternarPanel(l: Lado): void {
    if (this.panel() === l) {
      this.cerrarPanel();
      return;
    }
    clearTimeout(this.cierrePanel);
    this.panelSaliendo.set(false);
    this.panel.set(l);
  }

  protected cerrarPanel(): void {
    if (!this.panel() || this.panelSaliendo()) return;
    clearTimeout(this.cierrePanel);
    if (!this.browser || matchMedia('(prefers-reduced-motion: reduce)').matches) {
      this.panel.set(null);
      return;
    }
    this.panelSaliendo.set(true);
    this.cierrePanel = setTimeout(() => {
      this.panel.set(null);
      this.panelSaliendo.set(false);
    }, 260);
  }


  private disparador: HTMLElement | null = null;
  protected abrirModal(e: Event): void {
    this.disparador = (e.currentTarget as HTMLElement | null) ?? null;
    this.modal.set(true);
    setTimeout(() => this.dialogo()?.nativeElement.focus());
  }
  protected cerrarModal(): void {
    if (!this.modal()) return;
    this.modal.set(false);
    this.disparador?.focus({ preventScroll: true });
    this.disparador = null;
  }

  protected abrirHoja(l: Lado): void {
    this.qHoja.set('');
    // filters are kept per side while the page lives: with active ones the block stays open, so an empty list is never unexplained
    this.filtrosHoja.set(this.nFiltros(l) > 0);
    this.hoja.set(l);
  }

  protected elegir(l: Lado, slug: string): void {
    if (slug === this.slug(this.otro(l)) || slug === this.slug(l)) return;
    this.cerrarPanel();
    this.hoja.set(null);
    this.rayo.update((v) => v + 1);
    const p = this.par();
    const q = { a: l === 'a' ? slug : p?.a.slug ?? this.a(), b: l === 'b' ? slug : p?.b.slug ?? this.b() };
    void this.router.navigate([], { queryParams: q });
    if (this.browser) window.scrollTo({ top: 0, behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' });
  }
}
