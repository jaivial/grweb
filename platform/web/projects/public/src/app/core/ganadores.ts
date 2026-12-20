import { isPlatformBrowser } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, PLATFORM_ID, PendingTasks, inject, signal } from "@angular/core";
import { Injectable } from "@angular/core";
import { HttpClient } from "@angular/common/http";
import { firstValueFrom } from "rxjs";
import { esConReanudacion, GrIcon } from "@grcup/ui";
import { COMPETITION_SLUG } from "./competition";
import { I18n } from "./i18n";

/** One winner: first name + initial (the venue's full name never reaches the web). */
/** The raffle item the winner took (name, description and image of the prize), when the backoffice assigned one. */
export interface PremioGanador { nombre: string; descripcion?: string; imagenUrl?: string | null }
export interface GanadorSorteo { nombre: string; premio?: PremioGanador; en: string }
export interface GanadoresSorteo { id: string; nombre: string; ganadores: GanadorSorteo[] }
export interface Ganadores { visible: boolean; sorteos: GanadoresSorteo[] }

const BASE = `/api/competiciones/${COMPETITION_SLUG}/sorteo/ganadores`;

/**
 * Winners of the on-site draws (home + /sorteo). The backoffice switch and every draw travel as the public event
 * `sorteo.ganadores` (and prize changes as `rifa.items_actualizados`): this service follows the competition stream and refetches, so both pages are live without a
 * reload. One shared connection (root service) for every page that injects it.
 */
@Injectable({ providedIn: "root" })
export class GanadoresSorteoPublic {
  private readonly http = inject(HttpClient);
  private readonly browser = isPlatformBrowser(inject(PLATFORM_ID));
  /** undefined: loading · null: failed or hidden. */
  readonly datos = signal<Ganadores | null | undefined>(undefined);
  private enVuelo?: Promise<void>;

  constructor() {
    if (!this.browser) return;
    let t: ReturnType<typeof setTimeout> | undefined;
    const cerrar = esConReanudacion(() => {
      const es = new EventSource(`/api/competiciones/${COMPETITION_SLUG}/stream`);
      const recargar = () => {
        clearTimeout(t);
        t = setTimeout(() => void this.cargar(), 300);
      };
      es.addEventListener("sorteo.ganadores", recargar);
      // assigning, removing or renaming a prize changes the item shown next to each winner
      es.addEventListener("rifa.items_actualizados", recargar);
      return es;
    });
    inject(DestroyRef).onDestroy(() => {
      clearTimeout(t);
      cerrar();
    });
  }

  /** Loads (or reloads) the winners; concurrent calls share the request. */
  cargar(): Promise<void> {
    return (this.enVuelo ??= this.descargar().finally(() => (this.enVuelo = undefined)));
  }

  private async descargar(): Promise<void> {
    try {
      this.datos.set(await firstValueFrom(this.http.get<Ganadores>(BASE)));
    } catch {
      this.datos.set(null);
    }
  }
}

const T = {
  es: {
    eyebrow: "Sorteo presencial",
    titulo: "Ganadores",
    txt: "Los ganadores de cada sorteo, anunciados aquí en directo.",
    ganadores: (n: number) => `${n} ${n === 1 ? "ganador" : "ganadores"}`,
    premio: "Premio",
  },
  en: {
    eyebrow: "On-site raffle",
    titulo: "Winners",
    txt: "The winners of every draw, announced here live.",
    ganadores: (n: number) => `${n} ${n === 1 ? "winner" : "winners"}`,
    premio: "Prize",
  },
};

/** «Ganadores» section (home, above «Cómo será nuestro campeonato», and /sorteo): one card per sorteo with its
 *  winners. Nothing renders while the backoffice keeps them hidden or there is no winner yet. */
@Component({
  selector: "gr-sec-ganadores",
  imports: [GrIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: "block" },
  template: `
    @if (datos(); as g) {
      @if (g.visible && g.sorteos.length) {
        <section class="mx-auto flex max-w-[1440px] flex-col items-center gap-8 px-5 py-16 md:px-8 md:py-24 xl:px-[120px]" [attr.aria-label]="t().titulo">
          <div class="flex flex-col items-center gap-3 text-center">
            <p class="flex items-center gap-2.5 text-display-label text-text-tertiary"><span class="h-px w-7 bg-accent/60" aria-hidden="true"></span>{{ t().eyebrow }}<span class="h-px w-7 bg-accent/60" aria-hidden="true"></span></p>
            <h2 class="text-display-s italic md:text-display-m">{{ t().titulo }}</h2>
            <p class="max-w-[640px] text-body-m text-text-tertiary md:text-body-l">{{ t().txt }}</p>
          </div>
          <div class="grid w-full max-w-[1104px] gap-4 md:grid-cols-2 md:gap-5">
            @for (s of g.sorteos; track s.id) {
              <div class="grain flex flex-col gap-4 rounded-lg border border-line-subtle bg-bg-card p-4 md:p-6">
                <p class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-ui-h5"><span class="min-w-0 break-words">{{ s.nombre }}</span><span class="shrink-0 font-mono text-mono-xs text-text-tertiary">{{ t().ganadores(s.ganadores.length) }}</span></p>
                <ul class="flex flex-col gap-2">
                  @for (w of s.ganadores; track $index) {
                    @if (w.premio; as p) {
                      <!-- ganador con premio: imagen, título y descripción del ítem de la rifa -->
                      <li class="flex min-w-0 flex-col gap-3 rounded-md border border-white/8 bg-white/5 p-3 lg:flex-row lg:gap-4">
                        @if (p.imagenUrl) {
                          <img [src]="p.imagenUrl" [alt]="p.nombre" loading="lazy" class="aspect-video w-full shrink-0 rounded-sm border border-white/8 bg-bg-card object-contain lg:aspect-square lg:size-28" />
                        } @else {
                          <span class="grain-acento flex min-h-20 w-full shrink-0 items-center justify-center rounded-sm bg-[linear-gradient(135deg,#4c111b,#280d12_55%,#170c0e)] text-accent-text lg:size-28" aria-hidden="true"><gr-icon name="gift" [size]="32" /></span>
                        }
                        <div class="flex min-w-0 flex-1 flex-col gap-1">
                          <p class="flex flex-wrap items-center justify-between gap-x-2 gap-y-1">
                            <span class="flex min-w-0 items-center gap-1.5 text-label-m"><gr-icon name="trophy" [size]="14" class="shrink-0 text-accent-text" /><span class="min-w-0 break-words">{{ w.nombre }}</span></span>
                            <span class="shrink-0 font-mono text-mono-xs text-text-tertiary">{{ hora(w.en) }}</span>
                          </p>
                          <p class="font-mono text-mono-xs uppercase text-accent-text">{{ t().premio }}</p>
                          <p class="break-words text-body-m font-semibold text-text-primary">{{ p.nombre }}</p>
                          @if (p.descripcion) { <p class="break-words text-body-s text-text-tertiary">{{ p.descripcion }}</p> }
                        </div>
                      </li>
                    } @else {
                      <li class="flex min-w-0 items-center gap-3 rounded-sm bg-white/5 px-3 py-2">
                        <span class="flex size-8 shrink-0 items-center justify-center rounded-full bg-accent/12 text-accent-text"><gr-icon name="trophy" [size]="16" /></span>
                        <span class="min-w-0 flex-1 break-words text-label-m">{{ w.nombre }}</span>
                        <span class="shrink-0 font-mono text-mono-xs text-text-tertiary">{{ hora(w.en) }}</span>
                      </li>
                    }
                  }
                </ul>
              </div>
            }
          </div>
        </section>
      }
    }
  `,
})
export class GrSecGanadores {
  private readonly api = inject(GanadoresSorteoPublic);
  private readonly i18n = inject(I18n);
  protected readonly t = this.i18n.dict(T);
  protected readonly datos = this.api.datos;
  protected readonly hora = (iso: string) => new Intl.DateTimeFormat(this.i18n.locale(), { hour: "2-digit", minute: "2-digit", timeZone: "Europe/Madrid" }).format(new Date(iso));

  constructor() {
    void inject(PendingTasks).run(() => this.api.cargar());
  }
}
