import { ChangeDetectionStrategy, Component, DestroyRef, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { GrBadge, GrButton, GrIcon, GrSkeleton, GrToasts } from '@grcup/ui';
import { Competitions } from '../../core/competitions';
import { TituloMovil, errText } from '../../shared/ui';
import { EntradasApi, ESTADO_ENTRADA, RESULTADO, fechaCorta, type Detalle, type Resultado } from '../entradas/api';
import { Checkin } from './estado';
import { ResultadoCard } from './resultado';

/** What the scanner hands over when it opens this page (the answer of the scan and the QR read, if any). */
interface Escaneo {
  resultado: Resultado;
  qr?: string;
}

/**
 * Booking opened after scanning its QR (`checkin/entrada/:id`): the result of the scan, with the day it was made for,
 * and the booking itself (days, people inside each one, accesses).
 */
@Component({
  selector: 'bo-entrada-escaner',
  imports: [RouterLink, ResultadoCard, GrBadge, GrButton, GrIcon, GrSkeleton],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @let d = det();
    <div class="mx-auto flex max-w-md flex-col gap-4 pb-24 pt-2">
      <a routerLink="../../escaner" class="flex items-center gap-1 self-start text-ui-h4 hover:text-text-secondary"><gr-icon name="chevron-left" [size]="16" />Escáner</a>
      @if (r(); as x) {
        <bo-resultado [x]="x" [(personas)]="personas" [enviando]="enviando()" [online]="checkin.online()" [cola]="checkin.cola().length"
          (confirmar)="confirmar(x, $event)" (siguiente)="volver()" (buscar)="volver()" />
      }
      @if (d) {
        <section class="flex flex-col gap-3 rounded-lg border border-line-subtle bg-bg-card p-5">
          <div class="flex items-start justify-between gap-2">
            <div class="min-w-0"><p class="truncate text-label-l">{{ d.nombre }} {{ d.apellidos }}</p><p class="font-mono text-mono-xs text-text-tertiary">{{ d.codigo }}</p></div>
            <gr-badge [tone]="est[d.estado].tone">{{ est[d.estado].label }}</gr-badge>
          </div>
          <dl class="grid grid-cols-[110px_minmax(0,1fr)] gap-y-2 text-body-s">
            <dt class="text-text-tertiary">Personas</dt><dd>{{ d.personas }}</dd>
            <dt class="text-text-tertiary">Email</dt><dd class="truncate">{{ d.email || '—' }}</dd>
            <dt class="text-text-tertiary">Teléfono</dt><dd>{{ d.telefono || '—' }}</dd>
            @if (d.nota) { <dt class="text-text-tertiary">Nota</dt><dd>{{ d.nota }}</dd> }
          </dl>
          <h2 class="text-mono-xs uppercase text-text-tertiary">Días de la entrada</h2>
          <ul class="flex flex-col gap-1.5 text-body-s">
            @for (x of d.dias; track x.sesionId) {
              <li class="flex items-center justify-between gap-2" [class.text-text-tertiary]="r() && x.sesionId !== r()!.sesionId">
                <span>{{ x.nombre }}</span>
                <gr-badge [tone]="x.dentro >= d.personas ? 'success' : x.dentro > 0 ? 'info' : 'neutral'">{{ x.dentro }} de {{ d.personas }} dentro</gr-badge>
              </li>
            } @empty { <li class="text-text-tertiary">Sin días.</li> }
          </ul>
          <h2 class="text-mono-xs uppercase text-text-tertiary">Accesos</h2>
          <ul class="flex flex-col gap-1.5 text-body-s">
            @for (x of d.escaneos; track x.id) {
              <li class="flex items-center gap-2"><gr-badge [tone]="res[x.resultado].tone">{{ res[x.resultado].label }}</gr-badge><span class="font-mono text-mono-xs">{{ fechaCorta(x.at) }}</span>{{ x.puesto }} · {{ x.personas }} pers.</li>
            } @empty { <li class="text-text-tertiary">Sin escanear todavía.</li> }
          </ul>
        </section>
      } @else if (cargando()) {
        <gr-skeleton class="h-64 rounded-lg" />
      } @else if (error()) {
        <section class="flex flex-col items-center gap-3 rounded-lg border border-line-subtle bg-bg-card p-6 text-center">
          <p class="text-body-s text-text-secondary">{{ error() }}</p>
          <button grButton (click)="cargar()">Reintentar</button>
        </section>
      } @else if (!checkin.online()) {
        <p class="rounded-lg border border-warning/50 bg-warning/10 p-4 text-body-s text-text-secondary">Sin conexión: la ficha de la reserva se verá al volver la red. El escaneo ya está en la cola de este puesto.</p>
      }
      @if (!r() && !cargando()) { <button grButton variant="primary" size="l" (click)="volver()">Escanear siguiente</button> }
    </div>
  `,
})
export class EntradaEscanerPage {
  private readonly api = inject(EntradasApi);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly toasts = inject(GrToasts);
  private readonly titulo = inject(TituloMovil);
  private readonly comps = inject(Competitions);
  protected readonly checkin = inject(Checkin);
  protected readonly res = RESULTADO;
  protected readonly est = ESTADO_ENTRADA;
  protected readonly fechaCorta = fechaCorta;
  protected readonly r = signal<Resultado | null>(null);
  protected readonly det = signal<Detalle | null>(null);
  protected readonly personas = signal(1);
  protected readonly enviando = signal(false);
  protected readonly cargando = signal(true);
  protected readonly error = signal('');
  private readonly id = computed(() => this.route.snapshot.paramMap.get('id') ?? '');
  private readonly cid = computed(() => this.comps.current()?.id ?? '');
  private qr = '';

  constructor() {
    const escaneo = (typeof history !== 'undefined' ? (history.state?.escaneo ?? null) : null) as Escaneo | null;
    if (escaneo?.resultado) {
      this.r.set(escaneo.resultado);
      this.personas.set(Math.max(1, escaneo.resultado.pendientes));
      this.qr = escaneo.qr ?? '';
      // The answer is for this visit only: a reload keeps history.state, and a day-old «Entrada válida» with its
      // «Confirmar entrada» button would be a lie.
      history.replaceState({ ...history.state, escaneo: null }, '');
    }
    effect(() => {
      if (this.cid() && this.id()) untracked(() => void this.cargar());
    });
    effect(() => this.titulo.texto.set(this.r()?.codigo || this.det()?.codigo || 'Escaneo'));
    inject(DestroyRef).onDestroy(() => this.titulo.texto.set(''));
  }

  protected async cargar(): Promise<void> {
    this.cargando.set(true);
    this.error.set('');
    // Station, session and queue of this device (the scan is registered from them).
    await this.checkin.cargar();
    if (!this.checkin.online()) {
      this.cargando.set(false);
      return;
    }
    try {
      this.det.set(await this.api.detalle(this.cid(), this.id()));
    } catch (e) {
      this.error.set(errText(e));
    } finally {
      this.cargando.set(false);
    }
  }

  protected async confirmar(x: Resultado, forzar: boolean): Promise<void> {
    this.enviando.set(true);
    try {
      const r = await this.checkin.confirmar(x, this.personas(), this.qr, forzar);
      this.r.set(r);
      this.personas.set(Math.max(1, r.pendientes));
      void this.cargar();
    } catch (e) {
      this.toasts.error('No se pudo registrar la entrada', errText(e));
    } finally {
      this.enviando.set(false);
    }
  }

  /** Back to the scanner (the camera is started again there). This route is `checkin/entrada/:id`, so `..` only drops
   * the id: two levels up is `checkin`, where the scanner lives. */
  protected volver(): void {
    void this.router.navigate(['../../escaner'], { relativeTo: this.route });
  }
}
