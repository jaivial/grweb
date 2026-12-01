import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { I18n } from './i18n';
import type { PubGrupo, PubHorario } from './horarios';

const T = {
  es: { sesion: 'Sesión', grupo: 'Grupo', grupos: 'Grupos', y: 'y', F: 'Mujeres', M: 'Hombres' },
  en: { sesion: 'Session', grupo: 'Group', grupos: 'Groups', y: 'and', F: 'Women', M: 'Men' },
};

interface Linea { etiqueta: string; texto: string }

/** «-74 kg», «−74» → «-74» (as the official schedule writes them). */
const cat = (c: string) => c.replace('−', '-').replace(/\s?kg$/i, '').trim();

/**
 * One session of the schedule as in the official AEP schedule posts: «SESIÓN 2 · AEP 2» with the start time on the
 * right (white), and one line per group: «Grupo 3 · Hombres -105, -120 · nota». Consecutive groups with the same
 * classes merge («Grupos 11 y 12 · Hombres -93»). Sessions without groups (older versions) show sex + classes.
 */
@Component({
  selector: 'gr-sesion-horario',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'block' },
  template: `
    <article class="flex flex-col gap-3 rounded-xl border border-line-subtle bg-bg-card p-5 md:gap-4 md:px-8 md:py-7" data-ui="sesion-horario">
      <div class="flex items-start justify-between gap-4">
        <h3 class="text-display-xs leading-none md:text-display-m md:leading-none" data-ui="sesion-titulo">{{ titulo() }}</h3>
        <p class="shrink-0 font-mono text-[26px] leading-none font-medium text-white tabular-nums md:text-[44px]" data-ui="sesion-hora">{{ hora() }}</p>
      </div>
      <ul class="flex flex-col gap-1 text-body-m md:text-[1.25rem] md:leading-snug">
        @for (l of lineas(); track $index) {
          <li>@if (l.etiqueta) { <span class="font-semibold text-white">{{ l.etiqueta }}</span><span class="text-text-tertiary"> · </span> }<span class="text-text-secondary">{{ l.texto }}</span></li>
        }
      </ul>
      <ng-content />
    </article>
  `,
})
export class GrSesionHorario {
  private readonly t = inject(I18n).dict(T);
  readonly h = input.required<PubHorario>();
  /** Start time already formatted (HH:MM). */
  readonly hora = input.required<string>();
  /** Fallback number for old payloads without `numero`. */
  readonly indice = input(0);
  /** Weight classes text for sessions without groups («−52 / −57 kg»). */
  readonly pesos = input('');

  protected readonly titulo = computed(() => {
    const h = this.h();
    const ep = (h.ep ?? '').replace('-', ' ');
    return this.t().sesion + ' ' + (h.numero || this.indice()) + (ep ? ' · ' + ep : '');
  });

  protected readonly lineas = computed<Linea[]>(() => {
    const t = this.t();
    const h = this.h();
    const gs = h.grupos ?? [];
    if (!gs.length) {
      const sexo = h.sexo === 'F' ? t.F : h.sexo === 'M' ? t.M : '';
      return [{ etiqueta: '', texto: [sexo, this.pesos().replace(/\s?kg$/, '')].filter(Boolean).join(' ') }];
    }
    const texto = (g: PubGrupo) =>
      [g.femenino?.length ? t.F + ' ' + g.femenino.map(cat).join(', ') : '', g.masculino?.length ? t.M + ' ' + g.masculino.map(cat).join(', ') : '', g.nota ?? '']
        .filter(Boolean).join(' · ');
    const out: { nums: number[]; texto: string }[] = [];
    for (const g of gs) {
      const x = texto(g);
      const prev = out[out.length - 1];
      if (prev && prev.texto === x && prev.nums[prev.nums.length - 1] === g.numero - 1) prev.nums.push(g.numero);
      else out.push({ nums: [g.numero], texto: x });
    }
    return out.map((o) => ({
      etiqueta: o.nums.length === 1 ? t.grupo + ' ' + o.nums[0] : t.grupos + ' ' + o.nums.slice(0, -1).join(', ') + ' ' + t.y + ' ' + o.nums[o.nums.length - 1],
      texto: o.texto,
    }));
  });
}
