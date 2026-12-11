import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrIcon } from '@grcup/ui';
import { cat, kg } from '../../core/atletas';
import type { AtletaComparable, Ganador, Lado, ParComparador } from '../../core/comparador';
import { I18n, LocPipe } from '../../core/i18n';

/** Figma «Comparador / Retrato» and «Avatar»: B/N photo (grayscale + contrast) or the initials fallback. */
const BN = 'grayscale contrast-[1.15]';

/** Comparador / Avatar (L 64 · M 40 · S 32). */
@Component({
  selector: 'gr-comp-avatar',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'inline-flex shrink-0 items-center justify-center overflow-hidden rounded-full border border-line-strong bg-[linear-gradient(135deg,#2b2527,#141112)]', '[style.width.px]': 'px()', '[style.height.px]': 'px()' },
  template: `
    @if (atleta().fotoUrl && roto() !== atleta().fotoUrl) {
      <img [src]="atleta().fotoUrl" alt="" loading="lazy" decoding="async" (error)="roto.set(atleta().fotoUrl)" class="size-full object-cover ${BN}"
        [style.object-position]="atleta().focalX + '% ' + atleta().focalY + '%'" />
    } @else {
      <span class="font-display leading-none text-text-primary" [style.font-size.px]="px() * 0.4">{{ atleta().iniciales }}</span>
    }
  `,
})
export class CompAvatar {
  readonly atleta = input.required<AtletaComparable>();
  readonly size = input<'l' | 'm' | 's'>('m');
  protected readonly px = computed(() => ({ l: 64, m: 40, s: 32 })[this.size()]);
  /** URL of the photo that failed to load (another athlete\'s photo still tries). */
  protected readonly roto = signal('');
}

/** Comparador / Etiqueta lado (Punto | Pill): A red, B white. */
@Component({
  selector: 'gr-comp-lado',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'inline-flex shrink-0 items-center justify-center rounded-pill text-label-xs font-semibold', '[class]': 'clases()' },
  template: `{{ pill() ? t().enLado(lado()) : lado().toUpperCase() }}`,
})
export class CompLado {
  readonly lado = input.required<Lado>();
  readonly pill = input(false);
  protected readonly t = inject(I18n).dict(TL);
  protected readonly clases = computed(() => (this.lado() === 'a' ? 'bg-accent text-white ' : 'bg-white text-bg-base ') + (this.pill() ? 'h-6 px-2.5' : 'size-[22px]'));
}
const TL = { es: { enLado: (l: string) => 'En lado ' + l.toUpperCase() }, en: { enLado: (l: string) => 'On side ' + l.toUpperCase() } };

/** Comparador / VS: the slanted red plate with its offset shadow (no glow). L 120 · S 72. */
@Component({
  selector: 'gr-comp-vs',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'relative flex shrink-0 items-center justify-center', '[class]': 'grande() ? "size-[120px]" : "size-[72px]"', role: 'img', 'aria-label': 'VS' },
  template: `
    @if (grande()) {
      <span class="absolute top-0 left-1/2 h-[30px] w-px bg-gradient-to-b from-transparent to-line-strong"></span>
      <span class="absolute bottom-0 left-1/2 h-[30px] w-px bg-gradient-to-b from-line-strong to-transparent"></span>
    }
    <svg [attr.width]="w() + 4" [attr.height]="h() + 4" class="absolute" aria-hidden="true">
      <path [attr.d]="placa(4)" class="fill-accent-deep" />
      <path [attr.d]="placa(0)" class="fill-accent" />
    </svg>
    <span class="relative font-display tracking-[0.04em] text-white" [class]="grande() ? 'text-[34px]' : 'text-[22px]'" aria-hidden="true">VS</span>
  `,
})
export class CompVs {
  readonly grande = input(true);
  protected readonly w = computed(() => (this.grande() ? 96 : 62));
  protected readonly h = computed(() => (this.grande() ? 50 : 32));
  protected placa(o: number): string {
    const w = this.w(), h = this.h(), k = this.grande() ? 14 : 9;
    return `M${k + o} ${o} L${w + o} ${o} L${w - k + o} ${h + o} L${o} ${h + o} Z`;
  }
}

/** Comparador / Retrato (Desktop 340×440 · Tablet 248×320 · Móvil 156×200), red rim light towards the VS. */
@Component({
  selector: 'gr-comp-retrato',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'relative block overflow-hidden rounded-2xl border border-line-strong bg-bg-card max-md:rounded-lg w-[156px] h-[200px] md:w-[248px] md:h-[320px] xl:w-[340px] xl:h-[440px]' },
  template: `
    @if (atleta().fotoUrl && roto() !== atleta().fotoUrl) {
      <img [src]="atleta().fotoUrl" [alt]="atleta().nombre + ' ' + atleta().apellidos" decoding="async" (error)="roto.set(atleta().fotoUrl)"
        class="absolute inset-0 size-full object-cover ${BN}" [style.object-position]="atleta().focalX + '% ' + atleta().focalY + '%'" />
    } @else {
      <div class="absolute inset-0 flex items-center justify-center bg-[linear-gradient(120deg,#2b2527,#0e0c0d)] pb-[12%]">
        <span class="font-display text-[60px] leading-none text-white/92 md:text-[96px] xl:text-[132px]" aria-hidden="true">{{ atleta().iniciales }}</span>
      </div>
    }
    <div class="absolute inset-0 mix-blend-screen" [class]="lado() === 'a' ? 'bg-[linear-gradient(90deg,transparent_55%,rgb(196_43_62/0.55))]' : 'bg-[linear-gradient(270deg,transparent_55%,rgb(196_43_62/0.55))]'"></div>
    <div class="absolute inset-x-0 bottom-0 h-1/2 bg-gradient-to-b from-transparent to-bg-base/95"></div>
  `,
})
export class CompRetrato {
  readonly atleta = input.required<AtletaComparable>();
  readonly lado = input.required<Lado>();
  /** URL of the photo that failed to load (another athlete\'s photo still tries). */
  protected readonly roto = signal('');
}

/** Comparador / Cabecera atleta: retrato + nombre + club + chips (peso, nivel AEP) + «Ver perfil». */
@Component({
  selector: 'gr-comp-cabecera',
  imports: [CompRetrato, RouterLink, LocPipe, GrIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'flex w-[156px] flex-col items-center gap-2 text-center md:w-[248px] md:gap-3.5 xl:w-[340px]' },
  template: `
    @let a = atleta();
    <gr-comp-retrato [atleta]="a" [lado]="lado()" />
    <h2 class="text-display-body [text-shadow:0_0_12px_#000] md:text-display-xs xl:text-display-m">{{ a.nombre }} {{ a.apellidos }}</h2>
    <p class="-mt-1 text-body-xs text-text-tertiary md:text-body-s">{{ a.club }}@if (a.ciudad) { · {{ a.ciudad }} }</p>
    <div class="flex flex-wrap justify-center gap-1.5">
      @if (a.categoria) { <span class="inline-flex h-7 items-center rounded-md border border-accent bg-accent-deep/40 px-2.5 font-display text-[13px] text-white md:h-9 md:text-[15px]">{{ a.sexo }} {{ cat(a.categoria) }} kg</span> }
      @if (a.nivel) { <span class="inline-flex h-7 items-center rounded-md border border-line-strong px-2.5 font-display text-[13px] text-text-secondary md:h-9 md:text-[15px]">{{ a.nivel === 'aep3' ? 'AEP-3' : 'AEP-2' }}</span> }
    </div>
    <a [routerLink]="('/atletas/' + a.slug) | loc" class="hidden min-h-11 items-center gap-1.5 text-label-s text-accent-text hover:text-text-primary md:inline-flex">{{ t().perfil }} <gr-icon name="arrow-right" [size]="14" /></a>
  `,
})
export class CompCabecera {
  readonly atleta = input.required<AtletaComparable>();
  readonly lado = input.required<Lado>();
  protected readonly cat = cat;
  protected readonly t = inject(I18n).dict({ es: { perfil: 'Ver perfil' }, en: { perfil: 'View profile' } });
}

const TV = {
  es: { sq: 'Sentadilla', bp: 'Banca', dl: 'Muerto', total: 'Total', gl: 'Puntos GL', fuente: 'Mejores marcas declaradas por cada atleta en su perfil · puntos GL con el peso de su categoría · actualizado en tiempo real', mejor: 'mejor' },
  en: { sq: 'Squat', bp: 'Bench', dl: 'Deadlift', total: 'Total', gl: 'GL points', fuente: 'Best lifts declared by each athlete on their profile · GL points with the weight of their class · updated live', mejor: 'better' },
};

/** Comparador / Tabla VS: VS + Fila marca × 5 (Sentadilla, Banca, Muerto, Total, Puntos GL) + fuente. */
@Component({
  selector: 'gr-comp-tabla-vs',
  imports: [CompVs],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'flex w-full max-w-[600px] flex-col items-center gap-1 md:gap-2' },
  template: `
    @if (vs()) { <div class="max-md:hidden"><gr-comp-vs /></div> }
    <table class="w-full border-collapse">
      <caption class="sr-only">{{ par().a.nombre }} {{ par().a.apellidos }} vs {{ par().b.nombre }} {{ par().b.apellidos }}</caption>
      <tbody>
        @for (f of filas(); track f.k) {
          <tr class="border-b border-line-subtle">
            <td class="w-[42%] p-0"><div class="flex h-12 items-center justify-end gap-2 rounded-md px-3 md:h-[60px]" [class]="f.g === 'a' ? 'bg-[linear-gradient(90deg,transparent,rgb(196_43_62/0.14))]' : ''">
              @if (f.g === 'a') { <span class="text-[12px] text-accent-text" [attr.aria-label]="t().mejor">▲</span> }
              <span class="font-display text-[18px] md:text-[24px]" [class]="tono(f.g, 'a')">{{ f.a }}</span></div></td>
            <th scope="row" class="px-1 text-center text-[10px] font-medium tracking-[0.06em] text-text-tertiary uppercase md:w-[120px] md:text-label-xs md:tracking-[0.12em]">{{ f.label }}</th>
            <td class="w-[42%] p-0"><div class="flex h-12 items-center gap-2 rounded-md px-3 md:h-[60px]" [class]="f.g === 'b' ? 'bg-[linear-gradient(270deg,transparent,rgb(196_43_62/0.14))]' : ''">
              <span class="font-display text-[18px] md:text-[24px]" [class]="tono(f.g, 'b')">{{ f.b }}</span>
              @if (f.g === 'b') { <span class="text-[12px] text-accent-text" [attr.aria-label]="t().mejor">▲</span> }</div></td>
          </tr>
        }
      </tbody>
    </table>
    <p class="mt-1 max-w-[340px] text-center text-body-xs text-text-muted md:max-w-none">{{ t().fuente }}</p>
  `,
})
export class CompTablaVs {
  readonly par = input.required<ParComparador>();
  readonly vs = input(true);
  protected readonly t = inject(I18n).dict(TV);
  private readonly i18n = inject(I18n);
  protected readonly filas = computed(() => {
    const { a, b, ganador } = this.par();
    const t = this.t();
    const l = this.i18n.lang();
    const p = (n: number) => kg(n, l) + ' kg';
    const gl = (n?: number) => (n === undefined ? '—' : n.toLocaleString(l === 'en' ? 'en-GB' : 'es-ES', { minimumFractionDigits: 2, maximumFractionDigits: 2 }));
    return [
      { k: 'sq', label: t.sq, a: p(a.sq), b: p(b.sq), g: ganador.sq },
      { k: 'bp', label: t.bp, a: p(a.bp), b: p(b.bp), g: ganador.bp },
      { k: 'dl', label: t.dl, a: p(a.dl), b: p(b.dl), g: ganador.dl },
      { k: 'total', label: t.total, a: p(a.total), b: p(b.total), g: ganador.total },
      { k: 'gl', label: t.gl, a: gl(a.gl), b: gl(b.gl), g: ganador.gl },
    ];
  });
  protected tono(g: Ganador, lado: Lado): string {
    if (g === lado) return 'text-white [text-shadow:0_0_16px_rgb(196_43_62/0.45)]';
    return g === 'empate' || g === '' ? 'text-text-secondary' : 'text-text-muted';
  }
}
