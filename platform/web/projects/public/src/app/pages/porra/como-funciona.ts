/**
 * porra/como-funciona.ts — «¿Cómo funciona?» de la porra: un botón y una gr-sheet con cómo se juega (parimutuel), los
 * mercados, el premio, un ejemplo con cifras y la fórmula GL.
 */
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { GrIcon, GrSheet } from '@grcup/ui';
import { I18n } from '../../core/i18n';

const T = {
  es: {
    boton: '¿Cómo funciona?',
    titulo: 'Cómo funciona la porra',
    cerrar: 'Cerrar',
    queEs: 'Qué es',
    queEsTxt: 'Una porra con cuotas vivas: parten de la ficha de cada atleta y cambian con cada apuesta. Si aciertas, cobras lo apostado por la cuota del cierre.',
    mercados: 'Mercados',
    mercadosTxt: 'Hay cinco mercados por sexo y nivel (AEP-2 y AEP-3): ganador de la categoría de peso, mejor total IPF GL, mayor sentadilla, mayor press de banca y mayor peso muerto. Cada mercado tiene su propio bote y sus cuotas, independientes de los demás.',
    premio: 'Solo gana el primero',
    premioTxt: 'Solo cobra quien acierta el primer puesto. No hay premios de segundo ni de tercero.',
    cuota: 'Cuota',
    cuotaTxt: 'Cada mercado arranca con una cuota de partida para todos los atletas, calculada con su ficha (mejores marcas, total y puntos GL con su peso corporal): el favorito paga menos y el resto más. Después, cuota = (bote + apuesta de partida) / (apostado a ese atleta + su parte de partida): baja la del más apostado y sube la del menos apostado. Nunca es menor de 1,01.',
    recompensa: 'Tu premio',
    recompensaTxt: 'Tu premio = lo que apostaste al ganador × su cuota al cierre del mercado (como mínimo 1,01: si aciertas, siempre ganas algo).',
    ejemploTitulo: 'Ejemplo',
    ejemplo: 'Cuota del ganador al cierre: 5,00. Apostaste 200 monedas. Tu premio: 200 × 5,00 = 1.000 monedas.',
    empates: 'Empates',
    empatesTxt: 'Si dos atletas empatan en el primer puesto, se cobra con una cuota común calculada con lo apostado a los dos.',
    devolucion: 'Sin ganador apostado',
    devolucionTxt: 'Si nadie apostó al ganador, se devuelve todo: cada apuesta recupera su importe.',
    cierre: 'Cierre',
    cierreTxt: 'Los mercados cierran cuando se juzga el segundo intento del atleta. Hasta entonces la cuota puede cambiar.',
    gl: 'La puntuación GL',
    glTxt: 'GL = resultado × 100 / (A − B · e^(−C · peso corporal)). Coeficientes oficiales IPF 2020 para powerlifting clásico:',
    glHombres: 'Hombres: A = 1199,72839 · B = 1025,18162 · C = 0,00921.',
    glMujeres: 'Mujeres: A = 610,32796 · B = 1045,59282 · C = 0,03048.',
    monedas: 'Monedas de juego',
    monedasTxt: 'Las monedas son virtuales: no se compran, no se canjean por dinero y no tienen valor económico.',
  },
  en: {
    boton: 'How does it work?',
    titulo: 'How the pool works',
    cerrar: 'Close',
    queEs: 'What it is',
    queEsTxt: 'A pool with live odds: they start from each athlete’s profile and change with every bet. If you win, you collect your stake times the odds at the close.',
    mercados: 'Markets',
    mercadosTxt: 'There are five markets per sex and level (AEP-2 and AEP-3): weight class winner, best IPF GL total, heaviest squat, heaviest bench press and heaviest deadlift. Each market has its own pot and odds, independent of the others.',
    premio: 'Only the winner collects',
    premioTxt: 'Only those who get the first place collect. There are no prizes for second or third.',
    cuota: 'Odds',
    cuotaTxt: 'Every market starts with opening odds for all athletes, worked out from their profile (best lifts, total and GL points with their bodyweight): the favourite pays less and the rest more. Then odds = (pot + opening stake) / (staked on that athlete + his opening share): the most backed goes down and the least backed goes up. Never below 1.01.',
    recompensa: 'Your payout',
    recompensaTxt: 'Your payout = what you bet on the winner × his odds when the market closes (at least 1.01: a winning pick always earns something).',
    ejemploTitulo: 'Example',
    ejemplo: 'Odds of the winner at the close: 5.00. You bet 200 coins. Your payout: 200 × 5.00 = 1,000 coins.',
    empates: 'Ties',
    empatesTxt: 'If two athletes tie for first place, payouts use one shared odds worked out from what was staked on both.',
    devolucion: 'No stake on the winner',
    devolucionTxt: 'If nobody bet on the winner, everything is refunded: each bet gets its amount back.',
    cierre: 'Closing',
    cierreTxt: 'Markets close when the athlete’s 2nd attempt is judged. Until then the odds can change.',
    gl: 'The GL score',
    glTxt: 'GL = lift × 100 / (A − B · e^(−C · body weight)). Official IPF 2020 coefficients for classic powerlifting:',
    glHombres: 'Men: A = 1199.72839 · B = 1025.18162 · C = 0.00921.',
    glMujeres: 'Women: A = 610.32796 · B = 1045.59282 · C = 0.03048.',
    monedas: 'Game coins',
    monedasTxt: 'Coins are virtual: they are never bought, never exchanged for money and have no monetary value.',
  },
};

@Component({
  selector: 'gr-como-funciona',
  imports: [GrSheet, GrIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'contents' },
  template: `
    <button type="button" class="inline-flex min-h-11 items-center gap-2 px-1 text-label-s text-accent-text hover:underline underline-offset-4" aria-haspopup="dialog" (click)="abierta.set(true)">
      <gr-icon name="help" [size]="16" />{{ t().boton }}
    </button>
    <gr-sheet [abierto]="abierta()" [titulo]="t().titulo" [cerrarTxt]="t().cerrar" (cerrar)="abierta.set(false)">
      <div class="flex flex-col gap-5 pb-4 text-body-s text-text-secondary">
        <section class="flex flex-col gap-1.5"><h3 class="text-label-m text-text-primary">{{ t().queEs }}</h3><p>{{ t().queEsTxt }}</p></section>
        <section class="flex flex-col gap-1.5"><h3 class="text-label-m text-text-primary">{{ t().mercados }}</h3><p>{{ t().mercadosTxt }}</p></section>
        <section class="flex flex-col gap-1.5"><h3 class="text-label-m text-text-primary">{{ t().premio }}</h3><p>{{ t().premioTxt }}</p></section>
        <section class="flex flex-col gap-1.5"><h3 class="text-label-m text-text-primary">{{ t().cuota }}</h3><p>{{ t().cuotaTxt }}</p></section>
        <section class="flex flex-col gap-1.5"><h3 class="text-label-m text-text-primary">{{ t().recompensa }}</h3><p>{{ t().recompensaTxt }}</p></section>
        <section class="flex flex-col gap-1.5 rounded-md border border-line-subtle bg-bg-card p-3.5">
          <h3 class="text-label-m text-text-primary">{{ t().ejemploTitulo }}</h3><p class="font-mono text-body-xs">{{ t().ejemplo }}</p>
        </section>
        <section class="flex flex-col gap-1.5"><h3 class="text-label-m text-text-primary">{{ t().empates }}</h3><p>{{ t().empatesTxt }}</p></section>
        <section class="flex flex-col gap-1.5"><h3 class="text-label-m text-text-primary">{{ t().devolucion }}</h3><p>{{ t().devolucionTxt }}</p></section>
        <section class="flex flex-col gap-1.5"><h3 class="text-label-m text-text-primary">{{ t().cierre }}</h3><p>{{ t().cierreTxt }}</p></section>
        <section class="flex flex-col gap-1.5">
          <h3 class="text-label-m text-text-primary">{{ t().gl }}</h3><p>{{ t().glTxt }}</p>
          <p class="font-mono text-body-xs">{{ t().glHombres }}</p><p class="font-mono text-body-xs">{{ t().glMujeres }}</p>
        </section>
        <section class="flex flex-col gap-1.5"><h3 class="text-label-m text-text-primary">{{ t().monedas }}</h3><p>{{ t().monedasTxt }}</p></section>
      </div>
    </gr-sheet>
  `,
})
export class ComoFunciona {
  protected readonly i18n = inject(I18n);
  protected readonly t = this.i18n.dict(T);
  protected readonly abierta = signal(false);
}
