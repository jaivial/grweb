import { ChangeDetectionStrategy, Component, inject, input, signal } from '@angular/core';
import { GrAlert, GrToasts } from '@grcup/ui';
import { BoToggle, errText } from '../../shared/ui';
import { RifaApi } from './api';
import { SorteoApi } from './sorteo-api';

/**
 * «Resultados» tab: whether the winners of the on-site draws show on the web (home + /sorteo). One switch: the
 * change goes out as the public event `sorteo.ganadores`, so both pages update in real time without a reload.
 */
@Component({
  selector: 'bo-sorteo-resultados',
  imports: [BoToggle, GrAlert],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section class="mx-auto flex w-full max-w-3xl flex-col gap-5">
      @if (!puede()) {
        <gr-alert tone="warning" title="Tu rol no puede cambiar los resultados">
          Hace falta el permiso «sorteo.gestionar» para mostrar u ocultar los ganadores en la web.
        </gr-alert>
      }
      <div class="rounded-lg border border-line-subtle bg-bg-card p-4 sm:p-6">
        <div class="flex items-center gap-4">
          <div class="flex-1">
            <p class="text-label-m">Mostrar los ganadores de los sorteos en la web</p>
            <p class="mt-1 text-body-xs text-text-tertiary">Publica en la home (sección «Ganadores») y en /sorteo el ganador de cada sorteo, por orden. Se actualiza en directo cuando se realiza un sorteo.</p>
          </div>
          <bo-toggle [(value)]="visible" (changed)="guardar()" label="Mostrar los ganadores de los sorteos en la web" [disabled]="!puede() || cargando()" />
        </div>
        @if (error(); as e) { <p class="mt-3 text-body-xs text-error" role="alert">{{ e }}</p> }
      </div>
    </section>
  `,
})
export class SorteoResultados {
  readonly cid = input.required<string>();
  readonly puede = input(true);

  private readonly rifaApi = inject(RifaApi);
  private readonly sorteoApi = inject(SorteoApi);
  private readonly toasts = inject(GrToasts);

  protected readonly visible = signal(false);
  protected readonly cargando = signal(false);
  protected readonly error = signal('');

  constructor() {
    void this.cargar();
  }

  private async cargar(): Promise<void> {
    try {
      this.visible.set((await this.rifaApi.config(this.cid())).sorteoGanadoresVisible);
    } catch {
      this.error.set('No hemos podido cargar el estado actual.');
    }
  }

  protected async guardar(): Promise<void> {
    this.cargando.set(true);
    this.error.set('');
    try {
      await this.sorteoApi.ganadoresVisible(this.cid(), this.visible());
      this.toasts.success('Resultados', this.visible() ? 'Los ganadores se muestran en la web.' : 'Los ganadores están ocultos en la web.');
    } catch (e) {
      this.error.set(errText(e));
      void this.cargar();
    } finally {
      this.cargando.set(false);
    }
  }
}
