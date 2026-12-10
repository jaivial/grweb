import { ChangeDetectionStrategy, Component, ElementRef, computed, inject, input, output, signal } from '@angular/core';
import { GrIcon } from '@grcup/ui';
import { cat, kg } from '../../core/atletas';
import { ComparadorApi, type AtletaComparable, type Lado } from '../../core/comparador';
import { I18n } from '../../core/i18n';
import { CompAvatar, CompLado } from './piezas';

const T = {
  es: {
    atleta: (l: string) => 'Atleta ' + l, ph: 'Busca atleta por nombre o club…', borrar: 'Borrar búsqueda', filtros: 'Filtros y lista',
    ayuda: (n: number) => n + (n === 1 ? ' con marcas' : ' con marcas') + ' · ↑↓ para moverte · Enter para elegir', sin: (q: string) => 'Nadie con marcas coincide con «' + q + '»',
  },
  en: {
    atleta: (l: string) => 'Athlete ' + l, ph: 'Search athlete by name or club…', borrar: 'Clear search', filtros: 'Filters and list',
    ayuda: (n: number) => n + ' with lifts · ↑↓ to move · Enter to pick', sin: (q: string) => 'Nobody with lifts matches «' + q + '»',
  },
};

/**
 * Comparador / Selector atleta (desktop · tablet): side label + search combobox (debounce 250 ms, up to 8 options;
 * the other side's athlete is listed but blocked) + «Filtros y lista», which opens the panel below.
 */
@Component({
  selector: 'gr-comp-selector',
  imports: [GrIcon, CompAvatar, CompLado],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'relative flex w-full flex-col gap-2.5', '(document:click)': 'fuera($event)' },
  template: `
    @let t = tx();
    <div class="flex items-center gap-2"><gr-comp-lado [lado]="lado()" /><span class="text-mono-xs text-text-tertiary">{{ t.atleta(lado().toUpperCase()) }}</span></div>
    <label class="relative">
      <span class="sr-only">{{ t.atleta(lado().toUpperCase()) }}</span>
      <gr-icon name="search" [size]="18" class="absolute top-1/2 left-3 -translate-y-1/2 text-text-tertiary" />
      <input #campo type="search" role="combobox" autocomplete="off" [attr.aria-expanded]="abierto()" [attr.aria-controls]="idLista" [attr.aria-activedescendant]="activo() >= 0 ? idLista + '-' + activo() : null"
        [placeholder]="t.ph" [value]="q()" (input)="escribir($any($event.target).value)" (keydown)="teclado($event)" (focus)="q().length >= 2 && abierto.set(true)" (blur)="cerrarLuego()"
        class="h-12 w-full rounded-md border border-line-strong bg-bg-field/90 pr-11 pl-10 text-body-m backdrop-blur placeholder:text-text-muted focus:border-accent-text focus:outline-none [&::-webkit-search-cancel-button]:hidden" />
      @if (q()) { <button type="button" (click)="escribir(''); campo.focus()" [attr.aria-label]="t.borrar" class="absolute top-1/2 right-2.5 flex size-7 -translate-y-1/2 items-center justify-center rounded-full bg-white/10 text-text-tertiary hover:text-text-primary"><gr-icon name="x" [size]="14" /></button> }
    </label>
    @if (abierto()) {
      <div class="absolute top-[88px] right-0 left-0 z-30 flex flex-col gap-0.5 rounded-xl border border-line-strong bg-bg-surface p-1.5 shadow-[0_20px_48px_rgb(0_0_0/0.6)] transition-[opacity,translate] duration-200 starting:-translate-y-1 starting:opacity-0">
        <ul [id]="idLista" role="listbox" [attr.aria-label]="t.atleta(lado().toUpperCase())">
          @for (a of resultados(); track a.slug; let i = $index) {
            @let est = estado(a);
            <li [id]="idLista + '-' + i" role="option" [attr.aria-selected]="i === activo()" [attr.aria-disabled]="est !== 'libre' || null" (mousedown)="$event.preventDefault()" (click)="est === 'libre' && elegirUno(a)" (mouseenter)="activo.set(i)"
              class="flex items-center gap-3 rounded-lg border-l-[3px] px-3 py-2.5" [class]="est === 'bloqueado' ? 'border-transparent opacity-50' : i === activo() ? 'cursor-pointer border-accent bg-bg-raised' : 'cursor-pointer border-transparent'">
              <gr-comp-avatar [atleta]="a" size="m" />
              <span class="min-w-0 flex-1"><span class="block truncate text-label-s">{{ a.nombre }} {{ a.apellidos }}</span>
                <span class="block truncate text-body-xs text-text-tertiary">{{ a.club }} · {{ a.sexo }} {{ cat(a.categoria) }} kg@if (a.nivel) { · {{ a.nivel === 'aep3' ? 'AEP-3' : 'AEP-2' }} }</span></span>
              @if (est === 'actual') { <gr-comp-lado [lado]="lado()" [pill]="true" /> }
              @else if (est === 'bloqueado') { <gr-comp-lado [lado]="otro()" [pill]="true" /> }
              @else { <span class="text-right font-mono"><span class="block text-[13px]">{{ kg(a.total) }} kg</span><span class="block text-[11px] text-text-muted">TOTAL</span></span> }
            </li>
          } @empty { <li class="px-3 py-3 text-body-s text-text-tertiary">{{ t.sin(q()) }}</li> }
        </ul>
        @if (resultados().length) { <p class="px-3 pt-2 pb-1.5 text-body-xs text-text-muted">{{ t.ayuda(total()) }}</p> }
      </div>
    }
    <button type="button" (click)="abierto.set(false); filtros.emit()" [attr.aria-expanded]="filtrosAbiertos()"
      class="inline-flex h-11 w-fit items-center gap-2 rounded-pill border px-3.5 text-label-s transition-colors" [class]="filtrosAbiertos() ? 'border-accent bg-bg-raised' : 'border-line-strong bg-bg-card/80 hover:border-line-hover'">
      <gr-icon name="sliders" [size]="16" />{{ t.filtros }}
      @if (nFiltros()) { <span class="rounded-pill bg-accent px-1.5 text-label-xs text-white">{{ nFiltros() }}</span> }
      <gr-icon name="chevron-down" [size]="16" class="transition-transform duration-[260ms]" [class.rotate-180]="filtrosAbiertos()" />
    </button>
  `,
})
export class CompSelector {
  readonly lado = input.required<Lado>();
  readonly actual = input('');
  readonly rival = input('');
  readonly filtrosAbiertos = input(false);
  readonly nFiltros = input(0);
  readonly elegir = output<string>();
  readonly filtros = output<void>();

  protected readonly tx = inject(I18n).dict(T);
  private readonly i18n = inject(I18n);
  private readonly api = inject(ComparadorApi);
  private readonly el = inject<ElementRef<HTMLElement>>(ElementRef);
  protected readonly cat = cat;
  protected readonly idLista = 'gr-comp-' + Math.random().toString(36).slice(2, 8);
  protected readonly q = signal('');
  protected readonly abierto = signal(false);
  protected readonly resultados = signal<AtletaComparable[]>([]);
  protected readonly total = signal(0);
  protected readonly activo = signal(-1);
  protected readonly otro = computed<Lado>(() => (this.lado() === 'a' ? 'b' : 'a'));
  private espera: ReturnType<typeof setTimeout> | undefined;
  private seq = 0;

  protected escribir(v: string): void {
    this.q.set(v);
    clearTimeout(this.espera);
    if (v.trim().length < 2) {
      this.abierto.set(false);
      return;
    }
    this.espera = setTimeout(async () => {
      const n = ++this.seq;
      try {
        const l = await this.api.lista({ q: v.trim(), tam: 8 });
        if (n !== this.seq) return;
        this.resultados.set(l.atletas);
        this.total.set(l.total);
        this.activo.set(l.atletas.findIndex((a) => this.estado(a) === 'libre'));
        this.abierto.set(true);
      } catch {
        /* the list keeps the previous results */
      }
    }, 250);
  }

  protected teclado(e: KeyboardEvent): void {
    const r = this.resultados();
    if (e.key === 'Escape') { this.abierto.set(false); return; }
    if (!this.abierto() || !r.length) return;
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      const d = e.key === 'ArrowDown' ? 1 : -1;
      let i = this.activo();
      for (let k = 0; k < r.length; k++) {
        i = (i + d + r.length) % r.length;
        if (this.estado(r[i]) === 'libre') break;
      }
      this.activo.set(i);
    } else if (e.key === 'Enter') {
      e.preventDefault();
      const a = r[this.activo()];
      if (a && this.estado(a) === 'libre') this.elegirUno(a);
    }
  }

  protected elegirUno(a: AtletaComparable): void {
    this.elegir.emit(a.slug);
    this.q.set('');
    this.abierto.set(false);
  }

  protected cerrarLuego(): void {
    setTimeout(() => this.abierto.set(false), 150);
  }

  protected fuera(e: MouseEvent): void {
    if (this.abierto() && !this.el.nativeElement.contains(e.target as Node)) this.abierto.set(false);
  }

  protected estado(a: AtletaComparable): 'actual' | 'bloqueado' | 'libre' {
    return a.slug === this.actual() ? 'actual' : a.slug === this.rival() ? 'bloqueado' : 'libre';
  }
  protected kg(n: number): string { return kg(n, this.i18n.lang()); }
}
