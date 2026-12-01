/**
 * porra/navegacion.ts — navegación de la porra en dos pasos, igual en «Hacer porra», «En vivo» y la pestaña Porra del
 * directo. Paso 1 (sin ?grupo): las cinco categorías de apuesta. Paso 2 (?grupo=X sin ?prueba): dos botones cuadrados
 * AEP-2 / AEP-3. Paso 3 (?grupo y ?prueba): migas, pestañas Femenino / Masculino y debajo el contenido de cada vista
 * (proyectado); en categorías se ven todas las de peso en columna, sin pestañas. Todo el estado
 * vive en la URL (?sexo=F|M&grupo=categoria|gl|sq|bp|dl&prueba=aep2|aep3); ?vista se conserva al cambiar.
 * `ruta` dice dónde viven sus enlaces: /porra o la página del directo (pestaña Porra).
 */
import { isPlatformBrowser } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, ElementRef, Injector, PLATFORM_ID, afterNextRender, computed, effect, inject, input, signal, untracked, viewChild, viewChildren } from '@angular/core';
import { ParamMap, RouterLink } from '@angular/router';
import { GrIcon, type GrIconName } from '@grcup/ui';
import { I18n, LocPipe, type Lang } from '../../core/i18n';
import type { Mercado, Sexo } from '../../core/juegos';

export type Grupo = 'categoria' | 'gl' | 'sq' | 'bp' | 'dl';
export type Prueba = 'aep2' | 'aep3';
export const GRUPOS: readonly Grupo[] = ['categoria', 'gl', 'sq', 'bp', 'dl'];
export const PRUEBAS: readonly Prueba[] = ['aep2', 'aep3'];
export const PRUEBA_TXT: Record<Prueba, string> = { aep2: 'AEP-2', aep3: 'AEP-3' };

/** El peso de la categoría como número para ordenar («-63» → 63, «+84» → 84.5, «−120» → 120). */
export const pesoCategoria = (c: string | undefined): number => (c ? parseFloat(c.replace(/[^\d.]/g, '')) + (c.includes('+') ? 0.5 : 0) : 999);

/** Los mercados de un sexo, nivel y grupo (las categorías de menos a más peso). */
export function mercadosDe(ms: Mercado[], sexo: Sexo, grupo: Grupo, prueba: Prueba): Mercado[] {
  return ms
    .filter((m) => m.sexo === sexo && m.prueba === prueba && (grupo === 'categoria' ? m.tipo === 'categoria' : grupo === 'gl' ? m.tipo === 'gl' : m.tipo === 'movimiento' && m.movimiento === grupo))
    .sort((a, b) => pesoCategoria(a.categoria) - pesoCategoria(b.categoria));
}

export const pruebaDeUrl = (v: string | null): Prueba => (v === 'aep3' ? 'aep3' : 'aep2');
export const sexoDeUrl = (v: string | null): Sexo => (v === 'M' ? 'M' : 'F');
export const grupoDeUrl = (v: string | null): Grupo | null => ((GRUPOS as readonly string[]).includes(v ?? '') ? (v as Grupo) : null);

/** Los filtros de la porra tal como están en la URL (grupo null = paso de categorías). */
export interface FiltrosPorra {
  sexo: Sexo;
  grupo: Grupo | null;
  prueba: Prueba;
  /** ?prueba está en la URL: el nivel ya se eligió (si no, se enseñan los botones AEP-2 / AEP-3). */
  nivelElegido: boolean;
}
export function filtrosPorra(p: ParamMap): FiltrosPorra {
  return { sexo: sexoDeUrl(p.get('sexo')), grupo: grupoDeUrl(p.get('grupo')), prueba: pruebaDeUrl(p.get('prueba')), nivelElegido: p.has('prueba') };
}

/** Los mercados que se ven con los filtros (todas las categorías de peso, en columna); nada hasta elegir el nivel. */
export function mercadosSeleccion(ms: Mercado[], f: FiltrosPorra): Mercado[] {
  if (!f.grupo || !f.nivelElegido) return [];
  return mercadosDe(ms, f.sexo, f.grupo, f.prueba);
}

/** «Saldo AEP-2» (o «Balance AEP-2»): la etiqueta del saldo de un nivel. */
export const saldoNivelTxt = (prueba: Prueba, lang: Lang): string => (lang === 'en' ? 'Balance ' : 'Saldo ') + PRUEBA_TXT[prueba];

const T = {
  es: {
    sexo: 'Sexo',
    mercados: 'Mercados',
    categorias: 'Categorías',
    nivel: 'Nivel de la porra',
    eligeNivel: 'Elige el nivel',
    femenino: 'Femenino',
    masculino: 'Masculino',
    categoria: 'Ganador categoría de peso',
    gl: 'Mejor total IPF GL',
    sq: 'Mayor sentadilla',
    bp: 'Mayor press de banca',
    dl: 'Mayor peso muerto',
  },
  en: {
    sexo: 'Sex',
    mercados: 'Markets',
    categorias: 'Categories',
    nivel: 'Pool level',
    eligeNivel: 'Choose the level',
    femenino: 'Women',
    masculino: 'Men',
    categoria: 'Weight class winner',
    gl: 'Best IPF GL total',
    sq: 'Heaviest squat',
    bp: 'Heaviest bench press',
    dl: 'Heaviest deadlift',
  },
};

const ICONOS: Partial<Record<Grupo, GrIconName>> = { categoria: 'trophy', gl: 'gauge' };
/** Dibujos de línea (223 × 193 px, fondo transparente) de las tres pruebas de fuerza. */
const IMAGENES: Partial<Record<Grupo, string>> = {
  sq: 'https://jaimedigitalstudio.b-cdn.net/fer/media/icons/squat.webp',
  bp: 'https://jaimedigitalstudio.b-cdn.net/fer/media/icons/benchpress.webp',
  dl: 'https://jaimedigitalstudio.b-cdn.net/fer/media/icons/deadlift.webp',
};
/** Duración de cada mitad del cambio de paso (salida y entrada). */
const PASO_MS = 150;

/** El nivel de la porra (AEP-2 / AEP-3) como pestañas tipo pill. Cada enlace conserva el resto de la URL. */
@Component({
  selector: 'gr-porra-nivel',
  imports: [RouterLink, LocPipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <nav [attr.aria-label]="t().nivel" class="flex gap-2">
      @for (p of pruebas(); track p.v) {
        <a [routerLink]="ruta() | loc" [queryParams]="{ prueba: p.v }" queryParamsHandling="merge"
          class="inline-flex h-11 items-center rounded-pill border px-4 text-label-s transition-colors"
          [class]="prueba() === p.v ? 'border-accent bg-accent-deep/50 text-accent-text' : 'border-line-strong bg-bg-surface/60 text-text-secondary hover:text-text-primary'"
          [attr.aria-current]="prueba() === p.v ? 'true' : null">{{ p.l }}</a>
      }
    </nav>
  `,
})
export class PorraNivel {
  readonly prueba = input<Prueba>('aep2');
  readonly ruta = input('/porra');
  protected readonly i18n = inject(I18n);
  protected readonly t = this.i18n.dict(T);
  protected readonly pruebas = computed(() => PRUEBAS.map((v) => ({ v, l: PRUEBA_TXT[v] })));
}

/**
 * Navegación de la porra en dos pasos. Paso 1: las cinco categorías (icono y título). Paso 2 (con ?grupo):
 * migas, botones AEP-2 / AEP-3 y, con el nivel, pestañas de sexo y debajo el contenido proyectado. El cambio de paso se
 * desvanece (salida y entrada de 150 ms, sin animación con reducción de movimiento) y el foco va al título del paso
 * nuevo, o a la primera categoría al volver.
 */
@Component({
  selector: 'gr-porra-navegacion',
  imports: [RouterLink, LocPipe, GrIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'flex flex-col gap-4 @container' },
  template: `
    <div class="flex flex-col transition-opacity duration-150 ease-out motion-reduce:transition-none" [class.opacity-0]="saliendo()">
      @if (visible(); as g) {
        <div class="flex flex-col gap-4">
          <nav class="flex min-w-0 flex-wrap items-center gap-1" [attr.aria-label]="t().categorias">
            <a [routerLink]="ruta() | loc" [queryParams]="{ grupo: null, prueba: null }" queryParamsHandling="merge"
              class="inline-flex min-h-11 shrink-0 items-center gap-1 pr-2 text-label-s text-text-secondary transition-colors hover:text-text-primary">
              <gr-icon name="arrow-left" [size]="18" />{{ t().categorias }}
            </a>
            <span class="text-text-tertiary" aria-hidden="true">/</span>
            @if (nivelElegido()) {
              <a [routerLink]="ruta() | loc" [queryParams]="{ prueba: null }" queryParamsHandling="merge"
                class="inline-flex min-h-11 min-w-0 items-center truncate px-2 text-label-s text-text-secondary transition-colors hover:text-text-primary">{{ t()[g] }}</a>
              <span class="text-text-tertiary" aria-hidden="true">/</span>
              <h2 #titulo tabindex="-1" class="shrink-0 pl-2 text-label-m text-text-primary outline-none">{{ pruebaTxt[prueba()] }}</h2>
            } @else {
              <h2 #titulo tabindex="-1" class="min-w-0 truncate pl-2 text-label-m text-text-primary outline-none">{{ t()[g] }}</h2>
            }
          </nav>

          @if (!nivelElegido()) {
            <!-- paso 2: el nivel, dos botones cuadrados -->
            <nav class="mx-auto grid w-full max-w-md grid-cols-2 gap-3" [attr.aria-label]="t().eligeNivel">
              @for (p of pruebas; track p) {
                <a [routerLink]="ruta() | loc" [queryParams]="{ prueba: p }" queryParamsHandling="merge"
                  class="flex aspect-square flex-col items-center justify-center gap-2 rounded-md border border-line-subtle bg-bg-card p-4 text-center transition-colors hover:border-accent hover:bg-accent-deep/30">
                  <span class="font-display text-[2rem] leading-none text-text-primary uppercase italic md:text-[2.5rem]">{{ pruebaTxt[p] }}</span>
                </a>
              }
            </nav>
          } @else {
          <div class="flex border-b border-line-subtle" role="tablist" [attr.aria-label]="t().sexo">
            @for (s of sexos(); track s.v) {
              <a role="tab" [routerLink]="ruta() | loc" [queryParams]="{ sexo: s.v }" queryParamsHandling="merge"
                class="-mb-px flex h-11 flex-1 items-center justify-center border-b-2 text-label-s transition-colors"
                [class]="sexo() === s.v ? 'border-accent text-text-primary' : 'border-transparent text-text-tertiary hover:text-text-primary'"
                [attr.aria-selected]="sexo() === s.v">{{ s.l }}</a>
            }
          </div>

          <ng-content />
          }
        </div>
      } @else {
        <nav class="grid gap-2" [class]="dosColumnas() ? 'grid-cols-2' : 'grid-cols-2 md:grid-cols-3 lg:grid-cols-5'" [attr.aria-label]="t().mercados">
          @for (g of grupos(); track g.v) {
            <a #tarjeta [routerLink]="ruta() | loc" [queryParams]="{ grupo: g.v, sexo: null, prueba: null }" queryParamsHandling="merge"
              class="flex min-h-32 flex-col items-center justify-start gap-3 rounded-md border border-line-subtle bg-bg-card p-4 text-center transition-colors hover:border-line-strong">
              <span class="flex h-[42px] w-12 items-center justify-center md:h-14 md:w-16">
                @if (g.imagen; as src) {
                  <img [src]="src" alt="" width="223" height="193" loading="eager" decoding="async" class="h-full w-full object-contain" />
                } @else if (g.icono; as nombre) {
                  <gr-icon [name]="nombre" [size]="36" [stroke]="1.5" class="text-text-secondary [&>svg]:size-[42px] md:[&>svg]:size-[52px]" />
                }
              </span>
              <span class="block min-h-[2lh] text-label-m text-text-primary">{{ g.l }}</span>
            </a>
          }
        </nav>
      }
    </div>
  `,
})
export class PorraNavegacion {
  readonly sexo = input<Sexo>('F');
  /** El grupo elegido; null = paso de categorías. */
  readonly grupo = input<Grupo | null>(null);
  readonly prueba = input<Prueba>('aep2');
  /** ?prueba está en la URL (si no, el paso 2 enseña los botones AEP-2 / AEP-3). */
  readonly nivelElegido = input(false);
  /** Dónde van los enlaces: /porra, o la página del directo para su pestaña Porra. */
  readonly ruta = input('/porra');
  /** Las categorías siempre en dos columnas (la pestaña Porra del directo es estrecha). */
  readonly dosColumnas = input(false);
  protected readonly i18n = inject(I18n);
  protected readonly t = this.i18n.dict(T);
  protected readonly pruebas = PRUEBAS;
  protected readonly pruebaTxt = PRUEBA_TXT;
  private readonly injector = inject(Injector);
  private readonly reducido = isPlatformBrowser(inject(PLATFORM_ID)) && matchMedia('(prefers-reduced-motion: reduce)').matches;
  private readonly titulo = viewChild<ElementRef<HTMLElement>>('titulo');
  private readonly tarjetas = viewChildren<ElementRef<HTMLElement>>('tarjeta');

  /** El paso mostrado (undefined hasta el primer cambio, que no anima). */
  private readonly mostrado = signal<Grupo | null | undefined>(undefined);
  protected readonly visible = computed(() => {
    const m = this.mostrado();
    return m === undefined ? this.grupo() : m;
  });
  protected readonly saliendo = signal(false);
  private destino: Grupo | null | undefined;
  private temporizador: ReturnType<typeof setTimeout> | undefined;

  protected readonly sexos = computed(() => [
    { v: 'F' as Sexo, l: this.t().femenino },
    { v: 'M' as Sexo, l: this.t().masculino },
  ]);
  protected readonly grupos = computed(() => GRUPOS.map((v) => ({ v, l: this.t()[v], icono: ICONOS[v] ?? null, imagen: IMAGENES[v] ?? null })));

  constructor() {
    effect(() => {
      const g = this.grupo();
      untracked(() => this.mostrar(g));
    });
    inject(DestroyRef).onDestroy(() => clearTimeout(this.temporizador));
  }

  /** Las tarjetas del paso 1: en 6 columnas, 2 + 2 + 2 y 3 + 3; en 2, la última ocupa la fila. */
  private claseTarjeta(i: number): string {
    if (this.dosColumnas()) return i === 4 ? 'col-span-2' : '';
    if (i === 4) return '@[28rem]:col-span-2 @[40rem]:col-span-3';
    return i === 3 ? '@[40rem]:col-span-3' : '@[40rem]:col-span-2';
  }

  private mostrar(g: Grupo | null): void {
    if (this.mostrado() === undefined) {
      this.mostrado.set(g);
      this.destino = g;
      return;
    }
    if (g === this.destino) return;
    this.destino = g;
    clearTimeout(this.temporizador);
    if (this.reducido) {
      this.ver(g);
      return;
    }
    this.saliendo.set(true);
    this.temporizador = setTimeout(() => this.ver(g), PASO_MS);
  }

  private ver(g: Grupo | null): void {
    this.mostrado.set(g);
    this.saliendo.set(false);
    afterNextRender(() => (g ? this.titulo() : this.tarjetas()[0])?.nativeElement.focus(), { injector: this.injector });
  }
}
