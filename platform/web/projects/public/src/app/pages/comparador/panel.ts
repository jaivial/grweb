import { ChangeDetectionStrategy, Component, DestroyRef, PLATFORM_ID, computed, effect, inject, input, model, output, signal, untracked } from '@angular/core';
import { NgTemplateOutlet, isPlatformBrowser } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { GrIcon, GrSegmented, GrSelect, GrSkeleton } from '@grcup/ui';
import { cat, kg } from '../../core/atletas';
import { CATEGORIAS_PESO, ComparadorApi, type AtletaComparable, type Lado, type ListaComparador } from '../../core/comparador';
import { I18n } from '../../core/i18n';
import { JuegosEnVivo } from '../../core/juegos';
import { CompAvatar, CompLado } from './piezas';

/** Filters of one side (kept by the page, so reopening the panel restores them). */
export interface FiltrosLado {
  nivel: '' | 'aep2' | 'aep3';
  sexo: '' | 'F' | 'M';
  categoria: string;
  pagina: number;
}
export const SIN_FILTROS: FiltrosLado = { nivel: '', sexo: '', categoria: '', pagina: 1 };

const T = {
  es: {
    elige: (l: string) => 'Elige al atleta ' + l, cerrar: 'Cerrar', nivel: 'Nivel AEP', sexo: 'Sexo', peso: 'Categoría de peso', pesoP: 'Peso:', todas: 'Todas',
    hombres: 'Hombres', mujeres: 'Mujeres', limpiar: 'Limpiar filtros', enVivo: 'En directo', actualizando: 'Actualizando…',
    resumen: (n: number, p: number, ps: number) => n + (n === 1 ? ' atleta' : ' atletas') + ' con marcas · página ' + p + ' de ' + ps,
    rango: (a: number, b: number, n: number) => 'Mostrando ' + a + '–' + b + ' de ' + n, atleta: 'Atleta', sexoC: 'Sexo', catC: 'Cat.', nivelC: 'Nivel', total: 'Total', gl: 'GL',
    elegir: 'Elegir', vacioT: (f: string) => 'Nadie con marcas' + (f ? ' en ' + f : ''), vacioD: 'Prueba otra categoría o quita filtros. Si eres tú quien falta, completa tus marcas.',
    pag: 'Paginación', ant: 'Página anterior', sig: 'Página siguiente', fallo: 'No hemos podido cargar los atletas.', reintentar: 'Reintentar', contador: (n: number) => n + (n === 1 ? ' atleta con marcas' : ' atletas con marcas'),
  },
  en: {
    elige: (l: string) => 'Pick athlete ' + l, cerrar: 'Close', nivel: 'AEP level', sexo: 'Sex', peso: 'Weight class', pesoP: 'Weight:', todas: 'All',
    hombres: 'Men', mujeres: 'Women', limpiar: 'Clear filters', enVivo: 'Live', actualizando: 'Updating…',
    resumen: (n: number, p: number, ps: number) => n + (n === 1 ? ' athlete' : ' athletes') + ' with lifts · page ' + p + ' of ' + ps,
    rango: (a: number, b: number, n: number) => 'Showing ' + a + '–' + b + ' of ' + n, atleta: 'Athlete', sexoC: 'Sex', catC: 'Class', nivelC: 'Level', total: 'Total', gl: 'GL',
    elegir: 'Pick', vacioT: (f: string) => 'Nobody with lifts' + (f ? ' in ' + f : ''), vacioD: 'Try another class or clear the filters. If you are the one missing, complete your lifts.',
    pag: 'Pagination', ant: 'Previous page', sig: 'Next page', fallo: 'We could not load the athletes.', reintentar: 'Try again', contador: (n: number) => n + (n === 1 ? ' athlete with lifts' : ' athletes with lifts'),
  },
};

/**
 * Comparador / Panel filtros (desktop · tablet: tabla) and the list of Hoja selector móvil (móvil: tarjetas).
 * Filters: AEP level, sex and weight class (options depend on the sex; changing the sex resets it). Every change
 * refetches at once (the previous page stays on screen with a skeleton over it) and «atletas.comparador» on the
 * live stream reloads it. The athlete on this side is «Actual», the one on the other side «Bloqueado».
 */
@Component({
  selector: 'gr-comp-panel',
  imports: [NgTemplateOutlet, FormsModule, GrIcon, GrSegmented, GrSelect, GrSkeleton, CompAvatar, CompLado],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @let t = tx();
    @let l = lista();
    @if (modo() === 'tabla') {
      <div class="flex items-center gap-3 px-4 md:px-0">
        <div class="min-w-0 flex-1">
          <h2 class="text-display-xs">{{ t.elige(lado().toUpperCase()) }}</h2>
          <p class="text-body-s text-text-tertiary" aria-live="polite">{{ cargando() ? t.actualizando : l ? t.resumen(l.total, l.pagina, l.paginas) : '' }}</p>
        </div>
        @if (vivo.conectado()) { <span class="inline-flex h-7 items-center gap-1.5 rounded-pill border border-line-accent bg-accent-deep/40 px-2.5 text-mono-xs text-accent-text"><span class="size-1.5 animate-pulse rounded-full bg-accent-text"></span>{{ t.enVivo }}</span> }
        <button type="button" (click)="cerrar.emit()" [attr.aria-label]="t.cerrar" class="flex size-10 items-center justify-center rounded-full border border-line-strong text-text-secondary hover:text-text-primary"><gr-icon name="x" [size]="18" /></button>
      </div>
    }
    @if (verFiltros()) {
      <div class="flex flex-wrap items-end gap-x-7 gap-y-4" [class]="modo() === 'tabla' ? 'px-4 md:px-0' : 'flex-col items-stretch gap-3 rounded-lg bg-bg-card p-3.5'">
        <div class="flex flex-col gap-2">
          @if (modo() === 'tabla') { <span class="text-mono-xs text-text-tertiary">{{ t.nivel }}</span> }
          <div class="flex gap-2" role="group" [attr.aria-label]="t.nivel">
            @for (n of niveles; track n.v) {
              <button type="button" [attr.aria-pressed]="filtros().nivel === n.v" (click)="poner({ nivel: filtros().nivel === n.v ? '' : n.v })"
                class="inline-flex h-11 items-center gap-1.5 rounded-pill border px-4 text-label-s transition-colors" [class]="filtros().nivel === n.v ? 'border-accent bg-accent-deep/40 text-white' : 'border-line-strong text-text-secondary hover:text-text-primary'">
                <gr-icon [name]="filtros().nivel === n.v ? 'check' : 'plus'" [size]="14" />{{ n.label }}</button>
            }
          </div>
        </div>
        <div class="flex flex-col gap-2">
          @if (modo() === 'tabla') { <span class="text-mono-xs text-text-tertiary">{{ t.sexo }}</span> }
          <gr-segmented [options]="sexos()" [label]="t.sexo" [value]="filtros().sexo" (valueChange)="poner({ sexo: $any($event), categoria: '' })" />
        </div>
        <div class="flex flex-col gap-2">
          @if (modo() === 'tabla') { <span class="text-mono-xs text-text-tertiary">{{ t.peso }}</span> }
          <gr-select tipo="filtro" [etiqueta]="t.pesoP" [attr.aria-label]="t.peso" [ngModel]="filtros().categoria" (ngModelChange)="poner({ categoria: $event })">
            <option value="">{{ t.todas }}</option>
            @for (c of pesos(); track c) { <option [value]="c">{{ cat(c) }} kg</option> }
          </gr-select>
        </div>
        @if (hayFiltros()) { <button type="button" (click)="filtros.set(SIN)" class="min-h-11 text-left text-label-s text-accent-text hover:text-text-primary">{{ t.limpiar }}</button> }
      </div>
    }
    @if (modo() === 'tarjetas' && l) { <p class="text-mono-xs text-text-tertiary" aria-live="polite">{{ cargando() ? t.actualizando : q() ? l.total + ' · «' + q() + '»' : t.contador(l.total) }}</p> }

    @if (fallo()) {
      <p class="flex items-center gap-3 px-4 text-body-s text-text-secondary">{{ t.fallo }} <button type="button" class="text-label-s text-accent-text" (click)="cargar()">{{ t.reintentar }}</button></p>
    } @else if (!l || (cargando() && !l.atletas.length)) {
      <div class="flex flex-col gap-2 px-4 md:px-0">@for (i of [1, 2, 3, 4, 5]; track i) { <gr-skeleton class="h-14 w-full rounded-md" /> }</div>
    } @else if (!l.atletas.length) {
      <div class="flex flex-col items-center gap-2 px-4 py-6 text-center">
        <gr-icon name="search" [size]="32" class="text-text-tertiary" />
        <p class="text-h5">{{ t.vacioT(resumenFiltros()) }}</p>
        <p class="max-w-[460px] text-body-s text-text-tertiary">{{ t.vacioD }}</p>
      </div>
      <ng-content />
    } @else if (modo() === 'tabla') {
      <div class="relative overflow-hidden border-y border-line-subtle md:rounded-lg md:border" [class.opacity-60]="cargando()">
        <table class="w-full border-collapse text-left">
          <thead class="bg-bg-surface">
            <tr class="border-b border-line-strong text-mono-xs text-text-tertiary">
              <th scope="col" class="px-4 py-2.5 font-medium">{{ t.atleta }}</th>
              <th scope="col" class="hidden w-14 py-2.5 text-right font-medium lg:table-cell">{{ t.sexoC }}</th>
              <th scope="col" class="w-[72px] py-2.5 text-right font-medium lg:w-20">{{ t.catC }}</th>
              <th scope="col" class="w-16 py-2.5 text-right font-medium lg:w-[72px]">{{ t.nivelC }}</th>
              <th scope="col" class="hidden w-[72px] py-2.5 text-right font-medium lg:table-cell">SQ</th>
              <th scope="col" class="hidden w-[72px] py-2.5 text-right font-medium lg:table-cell">BP</th>
              <th scope="col" class="hidden w-[72px] py-2.5 text-right font-medium lg:table-cell">DL</th>
              <th scope="col" class="w-20 py-2.5 text-right font-medium lg:w-[88px]">{{ t.total }}</th>
              <th scope="col" class="w-14 py-2.5 text-right font-medium lg:w-16">{{ t.gl }}</th>
              <th scope="col" class="w-24 py-2.5 pr-4 lg:w-28"><span class="sr-only">{{ t.elegir }}</span></th>
            </tr>
          </thead>
          <tbody>
            @for (a of l.atletas; track a.slug) {
              @let est = estado(a);
              <tr class="border-b border-line-subtle transition-colors last:border-0" [class]="est === 'actual' ? 'bg-[linear-gradient(90deg,rgb(196_43_62/0.18),rgb(196_43_62/0.04)_50%,transparent)]' : est === 'bloqueado' ? 'opacity-45' : 'cursor-pointer hover:bg-bg-raised'"
                (click)="est === 'libre' && elegir.emit(a.slug)">
                <td class="px-4 py-2.5"><div class="flex items-center gap-2.5"><gr-comp-avatar [atleta]="a" size="s" />
                  <div class="min-w-0"><p class="truncate text-label-s">{{ a.nombre }} {{ a.apellidos }}</p><p class="truncate text-body-xs text-text-tertiary">{{ a.club }}</p></div></div></td>
                <td class="hidden text-right font-mono text-[13px] text-text-secondary lg:table-cell">{{ a.sexo }}</td>
                <td class="text-right font-mono text-[13px] text-text-secondary">{{ cat(a.categoria) }}</td>
                <td class="text-right font-mono text-[13px] text-text-secondary">{{ nivelTxt(a) }}</td>
                <td class="hidden text-right font-mono text-[13px] text-text-secondary lg:table-cell">{{ kg(a.sq) }}</td>
                <td class="hidden text-right font-mono text-[13px] text-text-secondary lg:table-cell">{{ kg(a.bp) }}</td>
                <td class="hidden text-right font-mono text-[13px] text-text-secondary lg:table-cell">{{ kg(a.dl) }}</td>
                <td class="text-right text-label-s">{{ kg(a.total) }}</td>
                <td class="text-right font-mono text-[13px] text-text-secondary">{{ glTxt(a) }}</td>
                <td class="pr-4 text-right">
                  @if (est === 'actual') { <gr-comp-lado [lado]="lado()" [pill]="true" /> }
                  @else if (est === 'bloqueado') { <gr-comp-lado [lado]="otro()" [pill]="true" /> }
                  @else { <button type="button" (click)="$event.stopPropagation(); elegir.emit(a.slug)" class="inline-flex min-h-11 items-center gap-1.5 text-label-s text-accent-text hover:text-text-primary" [attr.aria-label]="t.elegir + ' ' + a.nombre + ' ' + a.apellidos">{{ t.elegir }} <gr-icon name="arrow-right" [size]="14" /></button> }
                </td>
              </tr>
            }
          </tbody>
        </table>
      </div>
      <div class="flex flex-wrap items-center gap-3 px-4 md:px-0">
        <p class="flex-1 text-body-s text-text-tertiary">{{ t.rango((l.pagina - 1) * 15 + 1, (l.pagina - 1) * 15 + l.atletas.length, l.total) }}</p>
        <ng-container *ngTemplateOutlet="paginacion" />
      </div>
    } @else {
      <ul class="flex flex-col gap-2" [class.opacity-60]="cargando()">
        @for (a of l.atletas; track a.slug) {
          @let est = estado(a);
          <li>
            <button type="button" [disabled]="est !== 'libre'" [attr.aria-disabled]="est !== 'libre' || null" (click)="elegir.emit(a.slug)"
              class="flex min-h-16 w-full items-center gap-3 rounded-lg border px-3 py-3 text-left transition-colors active:bg-bg-raised"
              [class]="est === 'actual' ? 'border-accent bg-[linear-gradient(90deg,rgb(196_43_62/0.2),#221d1f)]' : est === 'bloqueado' ? 'border-line-subtle bg-bg-card opacity-45' : 'border-line-subtle bg-bg-card'">
              <gr-comp-avatar [atleta]="a" size="m" />
              <span class="min-w-0 flex-1"><span class="block truncate text-label-s">{{ a.nombre }} {{ a.apellidos }}</span>
                <span class="block truncate text-body-xs text-text-tertiary">{{ a.sexo }} {{ cat(a.categoria) }} kg@if (a.nivel) { · {{ nivelTxt(a) }} }</span></span>
              @if (est === 'actual') { <gr-comp-lado [lado]="lado()" [pill]="true" /> }
              @else if (est === 'bloqueado') { <gr-comp-lado [lado]="otro()" [pill]="true" /> }
              @else { <span class="text-right"><span class="block text-label-s">{{ kg(a.total) }} kg</span><span class="block font-mono text-[11px] text-text-muted">GL {{ glTxt(a) }}</span></span> }
            </button>
          </li>
        }
      </ul>
      @if (l.paginas > 1) { <div class="flex justify-center"><ng-container *ngTemplateOutlet="paginacion" /></div> }
    }

    <ng-template #paginacion>
      @if (l && l.paginas > 1) {
        <nav class="flex items-center gap-1.5" [attr.aria-label]="t.pag">
          <button type="button" class="flex size-11 items-center justify-center rounded-md border border-line-strong text-text-secondary disabled:opacity-40" [disabled]="l.pagina <= 1" (click)="ir(l.pagina - 1)" [attr.aria-label]="t.ant"><gr-icon name="chevron-left" [size]="16" /></button>
          @for (n of paginas(); track $index) {
            @if (n === 0) { <span class="px-1 text-text-tertiary">…</span> }
            @else { <button type="button" (click)="ir(n)" [attr.aria-current]="n === l.pagina ? 'page' : null" class="flex size-11 items-center justify-center rounded-md border text-label-m" [class]="n === l.pagina ? 'border-accent bg-accent text-white' : 'border-line-strong text-text-secondary hover:text-text-primary'">{{ n }}</button> }
          }
          <button type="button" class="flex size-11 items-center justify-center rounded-md border border-line-strong text-text-secondary disabled:opacity-40" [disabled]="l.pagina >= l.paginas" (click)="ir(l.pagina + 1)" [attr.aria-label]="t.sig"><gr-icon name="chevron-right" [size]="16" /></button>
        </nav>
      }
    </ng-template>
  `,
  host: { class: 'flex flex-col gap-5' },
})
export class CompPanel {
  readonly lado = input.required<Lado>();
  /** Slugs on each side right now. */
  readonly actual = input('');
  readonly rival = input('');
  readonly modo = input<'tabla' | 'tarjetas'>('tabla');
  readonly verFiltros = input(true);
  /** Free-text search (mobile sheet). */
  readonly q = input('');
  readonly filtros = model<FiltrosLado>(SIN_FILTROS);
  readonly elegir = output<string>();
  readonly cerrar = output<void>();

  protected readonly SIN = SIN_FILTROS;
  protected readonly tx = inject(I18n).dict(T);
  private readonly i18n = inject(I18n);
  private readonly api = inject(ComparadorApi);
  protected readonly vivo = inject(JuegosEnVivo);
  protected readonly lista = signal<ListaComparador | null>(null);
  protected readonly cargando = signal(false);
  protected readonly fallo = signal(false);
  protected readonly cat = cat;
  protected readonly niveles = [{ v: 'aep3' as const, label: 'AEP-3' }, { v: 'aep2' as const, label: 'AEP-2' }];
  protected readonly otro = computed<Lado>(() => (this.lado() === 'a' ? 'b' : 'a'));
  protected readonly sexos = computed(() => [{ value: 'M', label: this.tx().hombres }, { value: 'F', label: this.tx().mujeres }]);
  protected readonly pesos = computed(() => {
    const s = this.filtros().sexo;
    return s ? CATEGORIAS_PESO[s] : [...CATEGORIAS_PESO.M, ...CATEGORIAS_PESO.F].filter((c, i, a) => a.indexOf(c) === i);
  });
  protected readonly hayFiltros = computed(() => { const f = this.filtros(); return !!(f.nivel || f.sexo || f.categoria); });
  protected readonly resumenFiltros = computed(() => {
    const f = this.filtros();
    return [f.nivel === 'aep3' ? 'AEP-3' : f.nivel === 'aep2' ? 'AEP-2' : '', f.sexo === 'F' ? this.tx().mujeres : f.sexo === 'M' ? this.tx().hombres : '', f.categoria ? cat(f.categoria) + ' kg' : ''].filter(Boolean).join(' · ');
  });
  protected readonly paginas = computed(() => {
    const l = this.lista();
    if (!l) return [];
    const { pagina: p, paginas: n } = l;
    const out: number[] = [];
    for (let i = 1; i <= n; i++) if (i === 1 || i === n || Math.abs(i - p) <= 1) out.push(i);
    return out.flatMap((v, i) => (i && v - out[i - 1] > 1 ? [0, v] : [v]));
  });
  private seq = 0;
  private espera: ReturnType<typeof setTimeout> | undefined;

  constructor() {
    const browser = isPlatformBrowser(inject(PLATFORM_ID));
    if (browser) {
      this.vivo.conectar();
      inject(DestroyRef).onDestroy(() => { this.vivo.desconectar(); clearTimeout(this.espera); });
    }
    // filters and search: refetch at once (the search waits 250 ms for the typing to stop)
    let q = '';
    effect(() => {
      const f = this.filtros();
      const nq = this.q().trim();
      untracked(() => {
        clearTimeout(this.espera);
        if (nq !== q) { q = nq; this.espera = setTimeout(() => this.cargar(), 250); }
        else void this.cargar();
        void f;
      });
    });
    let v0 = this.vivo.versionComparador();
    effect(() => {
      const v = this.vivo.versionComparador();
      if (v !== v0) { v0 = v; untracked(() => void this.cargar(true)); }
    });
  }

  protected poner(c: Partial<FiltrosLado>): void {
    this.filtros.update((f) => ({ ...f, ...c, pagina: 1 }));
  }
  protected ir(p: number): void {
    this.filtros.update((f) => ({ ...f, pagina: p }));
  }

  async cargar(fresca = false): Promise<void> {
    const n = ++this.seq;
    const f = this.filtros();
    this.cargando.set(true);
    this.fallo.set(false);
    try {
      const l = await this.api.lista({ q: this.q().trim(), nivel: f.nivel, sexo: f.sexo, categoria: f.categoria, pagina: f.pagina }, fresca);
      if (n === this.seq) this.lista.set(l);
    } catch {
      if (n === this.seq) this.fallo.set(true);
    } finally {
      if (n === this.seq) this.cargando.set(false);
    }
  }

  protected estado(a: AtletaComparable): 'actual' | 'bloqueado' | 'libre' {
    return a.slug === this.actual() ? 'actual' : a.slug === this.rival() ? 'bloqueado' : 'libre';
  }
  protected kg(n: number): string { return kg(n, this.i18n.lang()); }
  protected nivelTxt(a: AtletaComparable): string { return a.nivel === 'aep3' ? 'AEP-3' : a.nivel === 'aep2' ? 'AEP-2' : '–'; }
  protected glTxt(a: AtletaComparable): string { return a.gl === undefined ? '—' : a.gl.toLocaleString(this.i18n.lang() === 'en' ? 'en-GB' : 'es-ES', { maximumFractionDigits: 1, minimumFractionDigits: 1 }); }
}
