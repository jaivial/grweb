/**
 * porra/graficas.ts — gráficas de «En vivo» (y del resumen de «Mis apuestas»), sin librerías: el bote de cada mercado
 * del nivel y sexo elegidos en barras, y el reparto del bote de cada mercado entre sus atletas en una barra apilada
 * (los cuatro más apostados y «Resto»). Cada mercado es independiente: grupo × nivel (AEP-2 / AEP-3) × sexo.
 */
import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { I18n } from '../../core/i18n';
import type { Mercado } from '../../core/juegos';
import { monedas } from './formato';

/** Atletas con color propio en la barra apilada; el resto se agrupa. */
const TOP = 4;
const COLORES = ['bg-accent', 'bg-warning', 'bg-success', 'bg-text-secondary', 'bg-line-strong'];

const T = {
  es: { botes: 'Bote por mercado', reparto: 'Reparto del bote', resto: 'Resto', sinPorras: 'Sin porras todavía', sinPorrasEn: 'Sin porras todavía: ' },
  en: { botes: 'Pot per market', reparto: 'Pot split', resto: 'Others', sinPorras: 'No picks yet', sinPorrasEn: 'No picks yet: ' },
};

@Component({
  selector: 'gr-graficas-mercados',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'flex flex-col gap-4' },
  template: `
    @if (conBotes() && botes().length > 1) {
      <figure class="flex flex-col gap-2 rounded-md border border-line-subtle bg-bg-card p-3.5">
        <figcaption class="font-mono text-[11px] tracking-[0.08em] text-text-tertiary uppercase">{{ t().botes }}</figcaption>
        <ul class="flex flex-col gap-1.5">
          @for (b of botes(); track b.id) {
            <li class="grid grid-cols-[minmax(0,9rem)_1fr_auto] items-center gap-2 text-body-xs">
              <span class="truncate text-text-secondary">{{ b.etiqueta }}</span>
              <span class="h-2.5 overflow-hidden rounded-pill bg-bg-field" aria-hidden="true"><span class="block h-full rounded-pill bg-accent transition-[width] duration-500 motion-reduce:transition-none" [style.width.%]="b.pct"></span></span>
              <span class="font-mono text-text-primary tabular-nums">{{ monedas(b.bote) }}</span>
            </li>
          }
        </ul>
      </figure>
    }
    <figure class="flex flex-col gap-3 rounded-md border border-line-subtle bg-bg-card p-3.5">
      <figcaption class="font-mono text-[11px] tracking-[0.08em] text-text-tertiary uppercase">{{ t().reparto }}</figcaption>
      @for (r of conPorras(); track r.id) {
        <div class="flex flex-col gap-1">
          @if (repartos().length > 1) { <p class="text-label-s text-text-primary">{{ r.etiqueta }}</p> }
            <div class="flex h-3 overflow-hidden rounded-pill bg-bg-field" role="img" [attr.aria-label]="r.resumen">
              @for (p of r.partes; track p.nombre; let i = $index) {
                <span class="h-full transition-[width] duration-500 motion-reduce:transition-none" [class]="colores[i]" [style.width.%]="p.pct"></span>
              }
            </div>
            <ul class="flex flex-wrap gap-x-3 gap-y-0.5 text-body-xs text-text-secondary" aria-hidden="true">
              @for (p of r.partes; track p.nombre; let i = $index) {
                <li class="inline-flex items-center gap-1"><span class="size-2 rounded-full" [class]="colores[i]"></span>{{ p.nombre }} {{ p.pct }}%</li>
              }
            </ul>
        </div>
      } @empty {
        <p class="text-body-xs text-text-tertiary">{{ t().sinPorras }}</p>
      }
      @if (conPorras().length && sinPorras().length) {
        <!-- los mercados sin porras, en una sola línea -->
        <p class="text-body-xs text-text-tertiary">{{ t().sinPorrasEn }}{{ sinPorras().join(' · ') }}</p>
      }
    </figure>
  `,
})
export class GraficasMercados {
  readonly mercados = input.required<Mercado[]>();
  /** La etiqueta de cada mercado, en el mismo orden. */
  readonly etiquetas = input.required<string[]>();
  /** Barras del bote por mercado (solo con más de un mercado). */
  readonly conBotes = input(true);
  protected readonly i18n = inject(I18n);
  protected readonly t = this.i18n.dict(T);
  protected readonly monedas = (v: number) => monedas(v, this.i18n.locale());
  protected readonly colores = COLORES;

  protected readonly botes = computed(() => {
    const ms = this.mercados();
    const max = Math.max(1, ...ms.map((m) => m.bote));
    return ms.map((m, i) => ({ id: m.id, etiqueta: this.etiquetas()[i] ?? m.titulo, bote: m.bote, pct: Math.round((m.bote / max) * 100) }));
  });

  protected readonly repartos = computed(() =>
    this.mercados().map((m, i) => {
      const total = m.opciones.reduce((s, o) => s + o.apostado, 0);
      const orden = [...m.opciones].filter((o) => o.apostado > 0).sort((a, b) => b.apostado - a.apostado);
      const partes = orden.slice(0, TOP).map((o) => ({ nombre: o.nombre, pct: total ? Math.round((o.apostado / total) * 100) : 0 }));
      const resto = orden.slice(TOP).reduce((s, o) => s + o.apostado, 0);
      if (resto > 0) partes.push({ nombre: this.t().resto, pct: Math.round((resto / total) * 100) });
      return { id: m.id, etiqueta: this.etiquetas()[i] ?? m.titulo, partes, resumen: partes.map((p) => p.nombre + ' ' + p.pct + '%').join(', ') };
    }),
  );
  protected readonly conPorras = computed(() => this.repartos().filter((r) => r.partes.length));
  protected readonly sinPorras = computed(() => this.repartos().filter((r) => !r.partes.length).map((r) => r.etiqueta));
}
