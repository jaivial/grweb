import { ChangeDetectionStrategy, Component, DestroyRef, ElementRef, computed, effect, inject, input, signal, untracked, viewChild } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { GrAlert, GrButton, GrEmpty, GrIconButton, GrInput, GrSkeleton, GrToasts } from '@grcup/ui';
import { Realtime } from '../../core/realtime';
import { Confirm, errText } from '../../shared/ui';
import { SorteoApi, type ParticipanteSorteo } from './sorteo-api';

interface Pendiente {
  tempId: string;
  nombre: string;
}

interface ParticipanteVista extends ParticipanteSorteo {
  pendiente: boolean;
}

/**
 * «Participantes» tab: fast manual sign-up for the in-person raffle. The input never waits for the request (it is
 * cleared and focused at once, optimistic row on top) so several names can be typed in a row; only errors toast.
 */
@Component({
  selector: 'bo-sorteo-participantes',
  imports: [FormsModule, GrAlert, GrButton, GrEmpty, GrIconButton, GrInput, GrSkeleton],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section class="mx-auto flex w-full max-w-3xl flex-col gap-5">
      @if (!puede()) {
        <gr-alert tone="warning" title="Tu rol no puede gestionar los participantes">
          Hace falta el permiso «sorteo.gestionar» para añadir o borrar participantes del sorteo.
        </gr-alert>
      }

      <form class="flex flex-col gap-3 rounded-lg border border-line-subtle bg-bg-card p-4 sm:p-6" (ngSubmit)="anadir()">
        <label for="sorteo-participante-nombre" class="text-label-m">Añadir participante</label>
        <div class="flex flex-col gap-2 sm:flex-row">
          <input #nombreInput grInput id="sorteo-participante-nombre" name="nombre" autocomplete="off" enterkeyhint="done" maxlength="100"
            placeholder="Nombre y apellidos" class="w-full sm:flex-1" [ngModel]="nombre()" (ngModelChange)="nombre.set($event)" [disabled]="!puede()" />
          <button type="submit" grButton variant="primary" class="sm:min-w-[132px]" [disabled]="!puede() || !nombre().trim()">Añadir</button>
        </div>
        @if (error(); as e) { <p class="text-body-xs text-error" role="alert">{{ e }}</p> }
        <p class="text-body-xs text-text-tertiary">Escribe un nombre y pulsa Enter para añadir y encadenar el siguiente. Un participante por persona con papeleta en efectivo.</p>
      </form>

      <section class="rounded-lg border border-line-subtle bg-bg-card p-4 sm:p-6">
        <div class="flex flex-wrap items-baseline justify-between gap-2">
          <h2 class="text-ui-h5">Participantes</h2>
          <p class="text-label-s text-text-secondary" aria-live="polite" aria-atomic="true">{{ total() }} {{ total() === 1 ? 'participante' : 'participantes' }}</p>
        </div>

        @let ps = participantes();
        @if (ps === null) {
          <gr-empty icon="wifi-off" title="No se pudo cargar la lista de participantes">
            <button grButton (click)="cargar()">Reintentar</button>
          </gr-empty>
        } @else if (ps === undefined) {
          <div class="mt-4 flex flex-col gap-2">
            <gr-skeleton class="h-14 rounded-md" /><gr-skeleton class="h-14 rounded-md" /><gr-skeleton class="h-14 rounded-md" />
          </div>
        } @else if (!ps.length) {
          <gr-empty icon="users" title="Aún no hay participantes" text="Añade el primero arriba: aparecerá al instante en la lista y se sincronizará con el resto de dispositivos." class="mt-2" />
        } @else {
          <ul class="mt-4 flex flex-col divide-y divide-line-subtle">
            @for (p of ps; track p.id; let i = $index) {
              <li class="flex min-h-14 items-center gap-3 py-2">
                <span class="flex h-8 min-w-12 shrink-0 items-center justify-center rounded-xs bg-bg-raised px-2 font-mono text-mono-xs text-text-tertiary" [class.opacity-50]="p.pendiente">{{ i + 1 }}/{{ total() }}</span>
                <p class="min-w-0 flex-1 break-words text-label-m">{{ p.nombre }}</p>
                @if (p.pendiente) { <span class="text-body-xs text-text-tertiary">Guardando…</span> }
                <button type="button" grIconButton icon="trash" kind="ghost" [label]="'Borrar ' + p.nombre" [disabled]="!puede() || p.pendiente || borrando() === p.id" (click)="borrar(p)"></button>
              </li>
            }
          </ul>
        }
      </section>
    </section>
  `,
})
export class SorteoParticipantes {
  readonly cid = input.required<string>();
  readonly puede = input(true);

  private readonly api = inject(SorteoApi);
  private readonly toasts = inject(GrToasts);
  private readonly confirm = inject(Confirm);
  private readonly realtime = inject(Realtime);
  private readonly inputEl = viewChild<ElementRef<HTMLInputElement>>('nombreInput');

  private readonly remotos = signal<ParticipanteSorteo[] | null | undefined>(undefined);
  private readonly pendientes = signal<Pendiente[]>([]);
  private readonly borrando = signal<string | null>(null);
  private seq = 0;
  private timer: ReturnType<typeof setTimeout> | undefined;

  protected readonly nombre = signal('');
  protected readonly error = signal<string | null>(null);
  protected readonly participantes = computed<ParticipanteVista[] | null | undefined>(() => {
    const r = this.remotos();
    if (r === null || r === undefined) return r;
    return [
      ...this.pendientes().map((p) => ({ id: p.tempId, nombre: p.nombre, createdAt: new Date().toISOString(), pendiente: true })),
      ...r.map((p) => ({ ...p, pendiente: false })),
    ];
  });
  protected readonly total = computed(() => this.participantes()?.length ?? 0);

  constructor() {
    effect(() => {
      if (!this.cid()) return;
      untracked(() => void this.cargar());
    });
    const sub = this.realtime.events.subscribe((e) => {
      if (e.tipo !== 'sorteo.participantes_actualizados') return;
      this.programarRefresco();
    });
    const resync = this.realtime.resync.subscribe(() => this.programarRefresco());
    inject(DestroyRef).onDestroy(() => {
      clearTimeout(this.timer);
      sub.unsubscribe();
      resync.unsubscribe();
    });
  }

  protected async cargar(): Promise<void> {
    const cid = this.cid();
    if (!cid) return;
    this.remotos.set(undefined);
    try {
      const lista = await this.api.participantes(cid);
      if (cid === this.cid()) this.remotos.set(lista);
    } catch {
      if (cid === this.cid()) this.remotos.set(null);
    }
  }

  private programarRefresco(): void {
    clearTimeout(this.timer);
    this.timer = setTimeout(() => void this.refrescar(), 350);
  }

  private async refrescar(): Promise<void> {
    const cid = this.cid();
    if (!cid) return;
    try {
      const lista = await this.api.participantes(cid);
      if (cid === this.cid()) this.remotos.set(lista);
    } catch {
      /* keep the list already on screen; errors of a background refresh do not wipe it */
    }
  }

  protected anadir(): void {
    if (!this.puede()) return;
    const nombre = this.nombre().trim();
    if (!nombre) return;
    if (nombre.length > 100) {
      this.error.set('El nombre admite como máximo 100 caracteres.');
      return;
    }
    this.error.set(null);
    const tempId = `tmp-${++this.seq}`;
    this.pendientes.update((l) => [{ tempId, nombre }, ...l]);
    // The input is cleared and focused at once: the request never blocks typing the next name.
    this.nombre.set('');
    this.inputEl()?.nativeElement.focus();
    void this.enviar(tempId, nombre);
  }

  private async enviar(tempId: string, nombre: string): Promise<void> {
    try {
      const lista = await this.api.anadirParticipante(this.cid(), nombre);
      this.remotos.set(lista);
      this.pendientes.update((l) => l.filter((p) => p.tempId !== tempId));
    } catch (e) {
      this.pendientes.update((l) => l.filter((p) => p.tempId !== tempId));
      this.toasts.error(errText(e, 'No se pudo añadir el participante.'));
      if (!this.nombre().trim()) this.nombre.set(nombre);
      this.inputEl()?.nativeElement.focus();
    }
  }

  protected async borrar(p: ParticipanteVista): Promise<void> {
    if (!this.puede() || p.pendiente) return;
    const ok = await this.confirm.ask({
      title: '¿Borrar participante?',
      text: `«${p.nombre}» se eliminará de la lista del sorteo.`,
      confirm: 'Borrar',
      danger: true,
    });
    if (!ok) return;
    this.borrando.set(p.id);
    const previos = this.remotos();
    if (previos) this.remotos.set(previos.filter((x) => x.id !== p.id));
    try {
      this.remotos.set(await this.api.borrarParticipante(this.cid(), p.id));
    } catch (e) {
      this.remotos.set(previos ?? null);
      this.toasts.error(errText(e, 'No se pudo borrar el participante.'));
    } finally {
      this.borrando.set(null);
    }
  }
}
