import { isPlatformBrowser } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, PLATFORM_ID, PendingTasks, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import { GrAlert, GrIcon, GrSkeleton, esConReanudacion } from '@grcup/ui';
import { Cms } from '../core/cms';
import { COMPETITION_SLUG } from '../core/competition';
import { I18n, LocPipe } from '../core/i18n';
import { Seo } from '../core/seo';
import { Page } from '../layout/page';
import { applySeo } from './content';

export interface IntentoAEP { kg: number; resultado: 'valido' | 'nulo' | 'pendiente' }
export interface LevantadorAEP {
  puesto?: number; nombre: string; club: string; pesoCorporal?: number; registrado: boolean;
  sq?: number; bp?: number; dl?: number; total?: number; gl?: number; intentos: Record<string, IntentoAEP[]>;
}
export interface GanadorMov { nombre: string; club: string; kg: number }
export interface CategoriaAEP { categoria: string; levantadores: LevantadorAEP[]; mejores: Record<string, GanadorMov | undefined> }
export interface SexoAEP { sexo: 'F' | 'M'; absoluto?: LevantadorAEP; categorias: CategoriaAEP[] }
export interface NivelAEP { nivel: string; sexos: SexoAEP[] }
export interface ResultadosAEP { niveles: NivelAEP[]; levantadores: number; actualizado: string }

const MOVS = ['sq', 'bp', 'dl'] as const;

const T = {
  es: {
    titulo: 'Resultados', accent: 'por nivel AEP', seccion: 'Resultados', seoT: 'Resultados por nivel AEP, sexo y categoría · GR Strength Cup',
    seoD: 'Clasificación en directo de la GR Strength Cup: ganador absoluto por puntos IPF GL de cada nivel AEP y sexo, y el mejor levantamiento de cada categoría de peso.',
    nivel: 'Nivel', sexo: 'Sexo', categoria: 'Categoría', todas: 'Todas', fem: 'Femenino', masc: 'Masculino',
    absEyebrow: 'Ganador absoluto', absTxt: 'Más puntos IPF GL con total válido.', sinAbs: 'Aún sin total válido',
    mejores: 'Mejor levantamiento', sinMarca: '—', mov: { sq: 'Sentadilla', bp: 'Press banca', dl: 'Peso muerto' } as Record<string, string>,
    movCorto: { sq: 'SQ', bp: 'BP', dl: 'DL' } as Record<string, string>,
    pos: 'Pos.', atleta: 'Atleta', peso: 'Peso', total: 'Total', gl: 'GL', noRegistrado: 'No registrado', intentos: 'Intentos',
    atletas: (n: number) => n + (n === 1 ? ' atleta' : ' atletas'), enDirecto: 'Se actualiza en directo', actualizado: 'Actualizado',
    falloT: 'No hemos podido cargar los resultados', falloD: 'Vuelve a intentarlo en unos segundos.', vacio: 'Todavía no hay resultados.',
    valido: 'válido', nulo: 'nulo', pendiente: 'pendiente', verDirecto: 'Ver en directo',
  },
  en: {
    titulo: 'Results', accent: 'by AEP level', seccion: 'Results', seoT: 'Results by AEP level, sex and class · GR Strength Cup',
    seoD: 'Live standings of the GR Strength Cup: absolute winner by IPF GL points of every AEP level and sex, and the best lift of every weight class.',
    nivel: 'Level', sexo: 'Sex', categoria: 'Class', todas: 'All', fem: 'Women', masc: 'Men',
    absEyebrow: 'Absolute winner', absTxt: 'Most IPF GL points with a valid total.', sinAbs: 'No valid total yet',
    mejores: 'Best lift', sinMarca: '—', mov: { sq: 'Squat', bp: 'Bench press', dl: 'Deadlift' },
    movCorto: { sq: 'SQ', bp: 'BP', dl: 'DL' },
    pos: 'Pos.', atleta: 'Athlete', peso: 'BW', total: 'Total', gl: 'GL', noRegistrado: 'Not registered', intentos: 'Attempts',
    atletas: (n: number) => n + (n === 1 ? ' athlete' : ' athletes'), enDirecto: 'Updates live', actualizado: 'Updated',
    falloT: 'We couldn’t load the results', falloD: 'Please try again in a few seconds.', vacio: 'No results yet.',
    valido: 'good', nulo: 'no lift', pendiente: 'pending', verDirecto: 'Watch live',
  },
};

/** /resultados: every lifter of the OpenLifter desks (with or without a GR Cup profile) by AEP level, sex and
 *  weight class, the absolute winner by IPF GL of each sex and level and the best lift of each class. Public, no
 *  account; it refetches on the public event `openlifter.resultados` (any change on a desk). */
@Component({
  selector: 'gr-resultados-aep',
  imports: [Page, GrAlert, GrIcon, GrSkeleton, RouterLink, LocPipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <gr-page [title]="t().titulo" [accent]="t().accent">
      @let r = res();
      @if (r === undefined) { <gr-skeleton class="h-96 rounded-lg" /> }
      @else if (r === null) { <gr-alert tone="warning" [title]="t().falloT">{{ t().falloD }}</gr-alert> }
      @else if (!r.niveles.length) { <p class="text-body-m text-text-secondary">{{ t().vacio }}</p> }
      @else {
        <div class="flex flex-wrap items-center justify-between gap-3">
          <p class="inline-flex items-center gap-2 text-mono-xs text-text-tertiary"><span class="size-2 animate-pulse rounded-full bg-success" aria-hidden="true"></span>{{ t().enDirecto }} · {{ t().actualizado }} {{ hora(r.actualizado) }}</p>
          <a [routerLink]="'/en-directo' | loc" class="inline-flex h-10 items-center gap-2 rounded-md border border-line-strong px-4 text-label-s text-text-secondary hover:text-text-primary"><gr-icon name="radio" [size]="16" />{{ t().verDirecto }}</a>
        </div>
        <!-- nivel AEP -->
        <div role="tablist" [attr.aria-label]="t().nivel" class="mt-6 flex gap-2 overflow-x-auto [scrollbar-width:none]">
          @for (n of r.niveles; track n.nivel) {
            <button type="button" role="tab" [attr.aria-selected]="nivel()?.nivel === n.nivel" (click)="elegirNivel(n.nivel)"
              class="inline-flex h-11 shrink-0 items-center rounded-full border px-5 text-label-m uppercase"
              [class]="nivel()?.nivel === n.nivel ? 'border-accent bg-accent/16 text-text-primary' : 'border-line-strong text-text-secondary hover:text-text-primary'">{{ nombreNivel(n.nivel) }}</button>
          }
        </div>
        @if (nivel(); as n) {
          <!-- ganador absoluto por sexo (IPF GL) -->
          <div class="mt-6 grid gap-3 md:grid-cols-2">
            @for (s of n.sexos; track s.sexo) {
              <div class="flex flex-wrap items-center gap-x-4 gap-y-2 rounded-lg border border-accent/40 bg-[linear-gradient(120deg,#3a0f17,#1b1112_70%)] p-5">
                <span class="flex size-12 shrink-0 items-center justify-center rounded-pill border border-[#c9a227]/60 bg-[#c9a227]/15 text-[#e3c25a]"><gr-icon name="award" [size]="22" /></span>
                <div class="min-w-0 flex-1">
                  <p class="text-mono-xs break-words text-text-tertiary uppercase">{{ t().absEyebrow }} · {{ nombreNivel(n.nivel) }} · {{ s.sexo === 'F' ? t().fem : t().masc }}</p>
                  @if (s.absoluto; as a) {
                    <p class="font-display text-[22px] leading-tight uppercase italic break-words md:text-[24px]">{{ a.nombre }}</p>
                    <p class="truncate text-body-xs text-text-tertiary">{{ a.club || t().noRegistrado }}</p>
                  } @else { <p class="text-body-s text-text-secondary">{{ t().sinAbs }}</p> }
                </div>
                @if (s.absoluto; as a) {
                  <div class="text-right max-sm:flex max-sm:w-full max-sm:items-baseline max-sm:gap-3 max-sm:pl-16 max-sm:text-left"><p class="font-display text-[28px] leading-none text-accent-text italic">{{ num(a.gl) }} GL</p><p class="text-mono-xs text-text-tertiary">{{ num(a.total) }} kg</p></div>
                }
              </div>
            }
          </div>
          <p class="mt-2 text-body-xs text-text-tertiary">{{ t().absTxt }}</p>

          <!-- sexo -->
          <div role="tablist" [attr.aria-label]="t().sexo" class="mt-8 flex gap-2">
            @for (s of n.sexos; track s.sexo) {
              <button type="button" role="tab" [attr.aria-selected]="sexo()?.sexo === s.sexo" (click)="sexoSel.set(s.sexo); catSel.set('')"
                class="inline-flex h-11 items-center rounded-full border px-5 text-label-m"
                [class]="sexo()?.sexo === s.sexo ? 'border-accent bg-accent/16 text-text-primary' : 'border-line-strong text-text-secondary hover:text-text-primary'">{{ s.sexo === 'F' ? t().fem : t().masc }}</button>
            }
          </div>
          @if (sexo(); as s) {
            <!-- categoría de peso -->
            <div class="mt-4 -mx-5 flex gap-2 overflow-x-auto px-5 [scrollbar-width:none] md:mx-0 md:flex-wrap md:px-0" [attr.aria-label]="t().categoria" role="group">
              <button type="button" (click)="catSel.set('')" [attr.aria-pressed]="!catSel()" class="inline-flex h-9 shrink-0 items-center rounded-full border px-4 text-label-s"
                [class]="!catSel() ? 'border-accent bg-accent/16 text-text-primary' : 'border-line-strong text-text-secondary'">{{ t().todas }}</button>
              @for (c of s.categorias; track c.categoria) {
                <button type="button" (click)="catSel.set(c.categoria)" [attr.aria-pressed]="catSel() === c.categoria" class="inline-flex h-9 shrink-0 items-center rounded-full border px-4 text-label-s tabular-nums"
                  [class]="catSel() === c.categoria ? 'border-accent bg-accent/16 text-text-primary' : 'border-line-strong text-text-secondary'">{{ cat(c.categoria) }}</button>
              }
            </div>

            @for (c of categorias(); track c.categoria) {
              <section class="mt-10" [attr.aria-label]="cat(c.categoria)">
                <header class="flex flex-wrap items-baseline justify-between gap-2">
                  <h2 class="font-display text-[26px] uppercase italic">{{ cat(c.categoria) }} <span class="text-text-tertiary">· {{ s.sexo === 'F' ? t().fem : t().masc }} · {{ nombreNivel(n.nivel) }}</span></h2>
                  <span class="text-mono-xs text-text-tertiary">{{ t().atletas(c.levantadores.length) }}</span>
                </header>
                <!-- ganador de cada movimiento en la categoría -->
                <div class="mt-4 grid gap-2 sm:grid-cols-3">
                  @for (m of movs; track m) {
                    <div class="flex min-w-0 items-center gap-3 rounded-md border border-line-subtle bg-bg-card p-3">
                      <span class="flex size-9 shrink-0 items-center justify-center rounded-full bg-accent/12 text-label-s text-accent-text">{{ t().movCorto[m] }}</span>
                      <div class="min-w-0 flex-1">
                        <p class="text-mono-xs text-text-tertiary uppercase">{{ t().mejores }} · {{ t().mov[m] }}</p>
                        @if (c.mejores[m]; as g) { <p class="truncate text-label-m">{{ g.nombre }}</p> } @else { <p class="text-body-s text-text-tertiary">{{ t().sinMarca }}</p> }
                      </div>
                      @if (c.mejores[m]; as g) { <p class="shrink-0 font-display text-[22px] italic tabular-nums">{{ num(g.kg) }}</p> }
                    </div>
                  }
                </div>
                <!-- clasificación de la categoría -->
                <ol class="mt-4 flex flex-col gap-2">
                  @for (l of c.levantadores; track l.nombre + $index) {
                    <li>
                      <details class="group rounded-md border border-line-subtle bg-bg-card open:border-line-strong">
                        <summary class="flex cursor-pointer list-none items-center gap-3 p-3 [&::-webkit-details-marker]:hidden">
                          <span class="flex size-9 shrink-0 items-center justify-center rounded-full font-display text-[18px] italic"
                            [class]="l.puesto === 1 ? 'bg-[#c9a227]/20 text-[#e3c25a]' : l.puesto === 2 ? 'bg-white/10 text-text-primary' : l.puesto === 3 ? 'bg-[#b0703e]/20 text-[#d79a66]' : 'bg-white/5 text-text-tertiary'">{{ l.puesto || '–' }}</span>
                          <div class="min-w-0 flex-1">
                            <p class="truncate text-label-m">{{ l.nombre }}</p>
                            <p class="flex flex-wrap items-center gap-x-2 text-body-xs text-text-tertiary">
                              <span class="truncate">{{ l.club }}</span>
                              @if (!l.registrado) { <span class="rounded-full border border-line-strong px-2 text-label-xs">{{ t().noRegistrado }}</span> }
                              @if (l.pesoCorporal) { <span class="tabular-nums">{{ num(l.pesoCorporal) }} kg</span> }
                            </p>
                          </div>
                          <div class="hidden gap-4 text-right text-mono-s tabular-nums text-text-secondary md:flex">
                            @for (m of movs; track m) { <span class="w-12">{{ mejor(l, m) }}</span> }
                          </div>
                          <div class="w-20 text-right">
                            <p class="font-display text-[20px] italic tabular-nums">{{ l.total ? num(l.total) : '—' }}</p>
                            @if (l.gl) { <p class="text-mono-xs text-accent-text tabular-nums">{{ num(l.gl) }} GL</p> }
                          </div>
                          <gr-icon name="chevron-down" [size]="16" class="shrink-0 text-text-tertiary transition-transform group-open:rotate-180" />
                        </summary>
                        <div class="grid gap-2 border-t border-line-subtle p-3 sm:grid-cols-3">
                          @for (m of movs; track m) {
                            <div>
                              <p class="text-mono-xs text-text-tertiary uppercase">{{ t().mov[m] }}</p>
                              <div class="mt-1 flex gap-1.5">
                                @for (i of l.intentos[m]; track $index) {
                                  <span class="inline-flex h-8 min-w-14 items-center justify-center rounded-sm border px-2 text-mono-s tabular-nums"
                                    [attr.title]="t()[i.resultado]"
                                    [class]="i.resultado === 'valido' ? 'border-success/60 bg-success/20 text-success' : i.resultado === 'nulo' ? 'border-danger/60 bg-danger/20 text-danger line-through' : 'border-line-strong text-text-tertiary'">{{ i.kg ? num(i.kg) : '—' }}</span>
                                }
                              </div>
                            </div>
                          }
                        </div>
                      </details>
                    </li>
                  }
                </ol>
              </section>
            }
          }
        }
      }
    </gr-page>
  `,
})
export class ResultadosAepPage {
  private readonly http = inject(HttpClient);
  private readonly i18n = inject(I18n);
  protected readonly t = this.i18n.dict(T);
  protected readonly movs = MOVS;
  /** undefined: loading · null: failed. */
  protected readonly res = signal<ResultadosAEP | null | undefined>(undefined);
  protected readonly nivelSel = signal('');
  protected readonly sexoSel = signal<'F' | 'M' | ''>('');
  protected readonly catSel = signal('');
  protected readonly nivel = computed(() => {
    const ns = this.res()?.niveles ?? [];
    return ns.find((n) => n.nivel === this.nivelSel()) ?? ns[0];
  });
  protected readonly sexo = computed(() => {
    const ss = this.nivel()?.sexos ?? [];
    return ss.find((s) => s.sexo === this.sexoSel()) ?? ss[0];
  });
  protected readonly categorias = computed(() => (this.sexo()?.categorias ?? []).filter((c) => !this.catSel() || c.categoria === this.catSel()));
  private enVuelo?: Promise<void>;

  constructor() {
    const cms = inject(Cms);
    const seo = inject(Seo);
    void inject(PendingTasks).run(async () => {
      await this.cargar();
      await applySeo(cms, seo, '/resultados', this.t().seoT, this.t().seoD);
    });
    if (!isPlatformBrowser(inject(PLATFORM_ID))) return;
    let tm: ReturnType<typeof setTimeout> | undefined;
    const cerrar = esConReanudacion(() => {
      const es = new EventSource(`/api/competiciones/${COMPETITION_SLUG}/stream`);
      const actualizar = () => {
        if (tm) return;
        tm = setTimeout(async () => {
          // A request sent before the event may still be reading the previous snapshot.
          await this.enVuelo;
          if (!tm) return;
          tm = undefined;
          void this.cargar();
        }, 250);
      };
      es.addEventListener('open', actualizar);
      es.addEventListener('openlifter.resultados', actualizar);
      return es;
    });
    inject(DestroyRef).onDestroy(() => { clearTimeout(tm); tm = undefined; cerrar(); });
  }

  private cargar(): Promise<void> {
    return (this.enVuelo ??= firstValueFrom(this.http.get<ResultadosAEP>(`/api/competiciones/${COMPETITION_SLUG}/openlifter/resultados`))
      .then((r) => this.res.set(r), () => { if (this.res() === undefined) this.res.set(null); })
      .finally(() => (this.enVuelo = undefined)));
  }

  protected elegirNivel(n: string) { this.nivelSel.set(n); this.sexoSel.set(''); this.catSel.set(''); }
  protected nombreNivel(n: string) { return n ? n.toUpperCase().replace(/^AEP/, 'AEP ') : 'AEP'; }
  protected cat(c: string) { return c ? c + ' kg' : '—'; }
  protected num(x?: number) { return x == null ? '' : new Intl.NumberFormat(this.i18n.locale(), { maximumFractionDigits: 2 }).format(x); }
  protected mejor(l: LevantadorAEP, m: string) { const v = (l as unknown as Record<string, number | undefined>)[m]; return v ? this.num(v) : '—'; }
  protected hora(iso: string) { return new Intl.DateTimeFormat(this.i18n.locale(), { hour: '2-digit', minute: '2-digit', second: '2-digit', timeZone: 'Europe/Madrid' }).format(new Date(iso)); }
}

