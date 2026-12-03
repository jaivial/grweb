import { ChangeDetectionStrategy, Component, computed, input, model, output } from '@angular/core';
import { GrButton, GrIcon, type GrIconName } from '@grcup/ui';
import { hora, type Resultado } from '../entradas/api';

/**
 * Result of a scan (Figma 59 · check-in móvil): valid, already used, wrong session, invalid, cancelled or saved
 * offline. Always says which day of the ticket the QR was scanned for.
 */
@Component({
  selector: 'bo-resultado',
  imports: [GrButton, GrIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @let x = this.x();
    <section class="flex flex-col items-center gap-2 rounded-xl border p-5 text-center" [class]="tarjeta()" aria-live="assertive">
      <span class="flex size-16 items-center justify-center rounded-full bg-current/15"><gr-icon [name]="icono()" [size]="26" /></span>
      <p class="text-ui-h3">{{ titulo() }}</p>
      <p class="text-label-l text-text-primary">{{ x.resultado === 'invalida' && !x.codigo ? 'Firma no reconocida' : x.codigo + (x.nombre ? ' · ' + x.nombre : '') }}</p>
      @if (x.sesion) { <p class="rounded-full bg-current/10 px-3 py-1 text-label-m">{{ dia() }}</p> }
      <p class="text-body-s text-text-secondary">{{ mensaje() }}</p>
      @if (x.resultado === 'valida' && !x.registrado && x.pendientes > 1) {
        <div class="flex items-center justify-center gap-3 text-text-primary"><button type="button" class="flex size-11 items-center justify-center rounded-full border border-line-strong hover:bg-bg-raised" aria-label="Menos" (click)="personas.set(max(1, personas() - 1))"><gr-icon name="minus" [size]="16" /></button>
          <span class="w-8 text-ui-h4">{{ personas() }}</span><button type="button" class="flex size-11 items-center justify-center rounded-full border border-line-strong hover:bg-bg-raised" aria-label="Más" (click)="personas.set(min(x.pendientes, personas() + 1))"><gr-icon name="plus" [size]="16" /></button></div>
      }
      @switch (x.registrado ? 'hecho' : x.resultado) {
        @case ('valida') { <button grButton variant="primary" size="l" class="mt-1 w-full" [loading]="enviando()" (click)="confirmar.emit(false)">Confirmar entrada ({{ personas() }})</button> }
        @case ('manual') { <button grButton variant="primary" size="l" class="mt-1 w-full" [loading]="enviando()" (click)="confirmar.emit(false)">Confirmar entrada ({{ personas() }})</button> }
        @case ('otra_sesion') { <button grButton size="l" class="mt-1 w-full" [loading]="enviando()" (click)="confirmar.emit(true)">Permitir igualmente</button> }
        @case ('invalida') { <button grButton size="l" class="mt-1 w-full" (click)="buscar.emit()">Buscar por nombre</button> }
        @default { <button grButton variant="primary" size="l" class="mt-1 w-full" (click)="siguiente.emit()">Escanear siguiente</button> }
      }
    </section>
  `,
})
export class ResultadoCard {
  readonly x = input.required<Resultado>();
  /** How many of the group enter (only while the entry is not registered yet). */
  readonly personas = model(1);
  readonly enviando = input(false);
  readonly online = input(true);
  readonly cola = input(0);
  /** Register the entry; true = «Permitir igualmente» (wrong session). */
  readonly confirmar = output<boolean>();
  readonly siguiente = output<void>();
  readonly buscar = output<void>();
  protected readonly max = Math.max;
  protected readonly min = Math.min;

  /** «Día 2 de 3 · Domingo mañana» when the ticket covers several days; the day alone otherwise. */
  protected readonly dia = computed(() => {
    const x = this.x();
    return x.dias && x.dias > 1 && x.dia ? `Día ${x.dia} de ${x.dias} · ${x.sesion}` : x.sesion;
  });
  protected readonly tarjeta = computed(() => {
    const x = this.x();
    if (x.registrado && !this.online()) return 'border-info/50 bg-info/10 text-info';
    return x.resultado === 'valida' || x.resultado === 'manual' ? 'border-success/50 bg-success/10 text-success' : x.resultado === 'invalida' || x.resultado === 'anulada' ? 'border-accent-text/50 bg-accent-deep/25 text-accent-text' : 'border-warning/50 bg-warning/10 text-warning';
  });
  protected readonly icono = computed<GrIconName>(() => {
    const x = this.x();
    if (x.registrado && !this.online()) return 'wifi-off';
    return ({ valida: 'circle-check', manual: 'circle-check', ya_usada: 'triangle-alert', otra_sesion: 'clock', invalida: 'circle-x', anulada: 'circle-x' } as const)[x.resultado];
  });
  protected readonly mensaje = computed(() => {
    const x = this.x();
    if (x.registrado && !this.online()) return 'Se validará al volver la red · ' + this.cola() + ' en cola';
    if (x.resultado === 'valida' && !x.registrado) return x.pendientes + (x.pendientes === 1 ? ' persona' : ' personas');
    // The day is already on the badge: repeating it here reads as a second, different day.
    if (x.registrado) return x.dentro + ' de ' + x.personas + ' dentro';
    if (x.resultado === 'ya_usada' && x.primera) return 'Entró a las ' + hora(x.primera) + (x.puestoAnterior ? ' · ' + x.puestoAnterior : '');
    return x.mensaje;
  });
  protected readonly titulo = computed(() => {
    const x = this.x();
    if (x.registrado && !this.online()) return 'Guardado sin conexión';
    if (x.registrado) return '¡Dentro!';
    return { valida: 'Entrada válida', manual: 'Entrada válida', ya_usada: 'Ya usada', otra_sesion: 'Sesión equivocada', invalida: 'QR no válido', anulada: 'Entrada anulada' }[x.resultado];
  });
}
