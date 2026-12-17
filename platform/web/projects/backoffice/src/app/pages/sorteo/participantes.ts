import { ChangeDetectionStrategy, Component, DestroyRef, ElementRef, computed, effect, inject, input, signal, untracked, viewChild } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { GrAlert, GrButton, GrEmpty, GrIconButton, GrInput, GrSkeleton, GrToasts } from '@grcup/ui';
import { Realtime } from '../../core/realtime';
import { BoCounter, BoHoja, Confirm, errText } from '../../shared/ui';
import { SorteoApi, type ParticipanteSorteo, type PrevioInyeccion } from './sorteo-api';

interface Pendiente {
  tempId: string;
  nombre: string;
}

interface ParticipanteVista extends ParticipanteSorteo {
  pendiente: boolean;
}

const esBoleto = (nombre: string): boolean => /^\d{4}$/.test(nombre);

/**
 * «Participantes» tab: fast manual sign-up for the in-person raffle and bulk ticket numbers («0007»).
 * The single-name input never waits for the request (it is cleared and focused at once, optimistic row on top) so
 * several names can be typed in a row; only errors toast. «Inyectar boletos» opens a bottom sheet on phones/tablets
 * and a modal on desktop: start and end counters, range check, duplicate check and only the new numbers are added.
 */
@Component({
  selector: 'bo-sorteo-participantes',
  imports: [FormsModule, BoCounter, BoHoja, GrAlert, GrButton, GrEmpty, GrIconButton, GrInput, GrSkeleton],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section class="mx-auto flex w-full max-w-3xl flex-col gap-5">
      @if (!puede()) {
        <gr-alert tone="warning" title="Tu rol no puede gestionar los participantes">
          Hace falta el permiso «sorteo.gestionar» para añadir o borrar participantes del sorteo.
        </gr-alert>
      }

      <form class="flex flex-col gap-3 rounded-lg border border-line-subtle bg-bg-card p-4 sm:p-6" (ngSubmit)="anadir()">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <label for="sorteo-participante-nombre" class="text-label-m">Añadir participante</label>
          <button type="button" grButton variant="secondary" icon="ticket" [disabled]="!puede()" (click)="abrirInyectar()">Inyectar boletos</button>
        </div>
        <div class="flex flex-col gap-2 sm:flex-row">
          <input #nombreInput grInput id="sorteo-participante-nombre" name="nombre" autocomplete="off" enterkeyhint="done" maxlength="100"
            placeholder="Nombre y apellidos o nº de boleto" class="w-full sm:flex-1" [ngModel]="nombre()" (ngModelChange)="nombre.set($event)" [disabled]="!puede()" />
          <button type="submit" grButton variant="primary" class="sm:min-w-[132px]" [disabled]="!puede() || !nombre().trim()">Añadir</button>
        </div>
        @if (error(); as e) { <p class="text-body-xs text-error" role="alert">{{ e }}</p> }
        <p class="text-body-xs text-text-tertiary">Escribe un nombre o un número de boleto y pulsa Enter para añadir y encadenar el siguiente. Un participante por persona con papeleta en efectivo.</p>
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
          <gr-empty icon="users" title="Aún no hay participantes" text="Añade el primero arriba o inyecta un rango de números de boleto: aparecerá al instante en la lista y se sincronizará con el resto de dispositivos." class="mt-2" />
        } @else {
          <ul class="mt-4 flex flex-col divide-y divide-line-subtle">
            @for (p of ps; track p.id; let i = $index) {
              <li class="flex min-h-14 items-center gap-3 py-2">
                <span class="flex h-8 min-w-12 shrink-0 items-center justify-center rounded-xs bg-bg-raised px-2 font-mono text-mono-xs text-text-tertiary" [class.opacity-50]="p.pendiente">{{ i + 1 }}/{{ total() }}</span>
                <p class="min-w-0 flex-1 break-words text-label-m" [class.font-mono]="esBoleto(p.nombre)">{{ p.nombre }}</p>
                @if (p.pendiente) { <span class="text-body-xs text-text-tertiary">Guardando…</span> }
                <button type="button" grIconButton icon="trash" kind="ghost" [label]="'Borrar ' + p.nombre" [disabled]="!puede() || p.pendiente || borrando() === p.id" (click)="borrar(p)"></button>
              </li>
            }
          </ul>
        }
      </section>
    </section>

    <bo-hoja [abierto]="hoja()" [titulo]="paso() === 'rango' ? 'Inyectar boletos' : 'Revisar boletos'" (cerrar)="cerrarInyectar()">
      @if (paso() === 'rango') {
        <p class="text-body-s text-text-secondary">Se añaden como participantes los números de boleto del rango, con 4 dígitos (por ejemplo, <span class="font-mono">0200</span>).</p>
        <div class="mt-4 flex flex-col gap-3">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <span class="text-label-s text-text-primary">Número inicial</span>
            <bo-counter label="Número inicial" [(value)]="inicio" [min]="0" [max]="9999" [disabled]="comprobando()" />
          </div>
          <div class="flex flex-wrap items-center justify-between gap-3">
            <span class="text-label-s text-text-primary">Número final</span>
            <bo-counter label="Número final" [(value)]="fin" [min]="0" [max]="9999" [disabled]="comprobando()" />
          </div>
        </div>
        <p class="mt-3 text-body-xs text-text-tertiary">Del <span class="font-mono">{{ formato(inicio()) }}</span> al <span class="font-mono">{{ formato(fin()) }}</span> inclusive.</p>
        @if (errorRango(); as e) { <p class="mt-2 text-body-s text-error" role="alert">{{ e }}</p> }
        @if (errorComprobar(); as e) { <p class="mt-2 text-body-s text-error" role="alert">{{ e }}</p> }
      } @else if (previo(); as p) {
        @if (!p.nuevos.length) {
          <gr-alert tone="warning" title="Esos números ya existen">
            Los {{ p.total }} {{ p.total === 1 ? 'número' : 'números' }} del rango <span class="font-mono">{{ formato(p.inicio) }}</span>–<span class="font-mono">{{ formato(p.fin) }}</span> ya son participantes de este sorteo. No se añadirá ninguno.
          </gr-alert>
        } @else if (p.existentes.length) {
          <gr-alert tone="warning" title="Algunos números ya existen">
            {{ p.existentes.length }} de los {{ p.total }} números del rango ya son participantes de este sorteo ({{ listarExistentes(p) }}). Solo se añadirán los {{ p.nuevos.length }} que no existen: <span class="font-mono">{{ rangos(p.nuevos) }}</span>.
          </gr-alert>
        } @else {
          <p class="text-body-s text-text-secondary">Se añadirán {{ p.nuevos.length }} {{ p.nuevos.length === 1 ? 'participante' : 'participantes' }} con los números <span class="font-mono">{{ rangos(p.nuevos) }}</span>. No existe ninguno todavía en este sorteo.</p>
        }
        @if (errorInyectar(); as e) { <p class="mt-2 text-body-s text-error" role="alert">{{ e }}</p> }
      }
      <div hojaAcciones class="flex w-full flex-wrap justify-end gap-2">
        @if (paso() === 'rango') {
          <button type="button" grButton variant="ghost" (click)="cerrarInyectar()">Cancelar</button>
          <button type="button" grButton variant="primary" [loading]="comprobando()" [disabled]="!!errorRango()" (click)="comprobar()">Comprobar</button>
        } @else {
          <button type="button" grButton variant="ghost" [disabled]="inyectando()" (click)="volverRango()">Cambiar rango</button>
          <button type="button" grButton variant="ghost" [disabled]="inyectando()" (click)="cerrarInyectar()">Cancelar</button>
          @if (previo(); as p) {
            @if (p.nuevos.length) {
              <button type="button" grButton variant="primary" [loading]="inyectando()" (click)="inyectar()">{{ p.existentes.length ? (p.nuevos.length === 1 ? 'Añadir solo el nuevo' : 'Añadir solo los ' + p.nuevos.length + ' nuevos') : (p.nuevos.length === 1 ? 'Añadir 1 boleto' : 'Añadir ' + p.nuevos.length + ' boletos') }}</button>
            }
          }
        }
      </div>
    </bo-hoja>
  `,
})
export class SorteoParticipantes {
  readonly cid = input.required<string>();
  readonly sorteoId = input.required<string>();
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
  protected readonly esBoleto = esBoleto;
  protected readonly formato = (n: number): string => String(n).padStart(4, '0');
  protected readonly participantes = computed<ParticipanteVista[] | null | undefined>(() => {
    const r = this.remotos();
    if (r === null || r === undefined) return r;
    return [
      ...this.pendientes().map((p) => ({ id: p.tempId, nombre: p.nombre, createdAt: new Date().toISOString(), pendiente: true })),
      ...r.map((p) => ({ ...p, pendiente: false })),
    ];
  });
  protected readonly total = computed(() => this.participantes()?.length ?? 0);

  // Inyección de boletos: hoja (mobile/tablet) o modal (desktop).
  protected readonly hoja = signal(false);
  protected readonly paso = signal<'rango' | 'revisar'>('rango');
  protected readonly inicio = signal(1);
  protected readonly fin = signal(2);
  protected readonly comprobando = signal(false);
  protected readonly inyectando = signal(false);
  protected readonly previo = signal<PrevioInyeccion | null>(null);
  protected readonly errorComprobar = signal<string | null>(null);
  protected readonly errorInyectar = signal<string | null>(null);
  protected readonly errorRango = computed(() => (this.inicio() >= this.fin() ? 'El número inicial tiene que ser menor que el final.' : null));

  constructor() {
    effect(() => {
      if (!this.cid() || !this.sorteoId()) return;
      untracked(() => {
        this.pendientes.set([]);
        this.hoja.set(false);
        void this.cargar();
      });
    });
    const sub = this.realtime.events.subscribe((e) => {
      if (e.tipo !== 'sorteo.participantes_actualizados' || !esteSorteo(e.datos, this.sorteoId())) return;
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
    const sid = this.sorteoId();
    if (!cid || !sid) return;
    this.remotos.set(undefined);
    try {
      const lista = await this.api.participantes(cid, sid);
      if (cid === this.cid() && sid === this.sorteoId()) this.remotos.set(lista);
    } catch {
      if (cid === this.cid() && sid === this.sorteoId()) this.remotos.set(null);
    }
  }

  private programarRefresco(): void {
    clearTimeout(this.timer);
    this.timer = setTimeout(() => void this.refrescar(), 350);
  }

  private async refrescar(): Promise<void> {
    const cid = this.cid();
    const sid = this.sorteoId();
    if (!cid || !sid) return;
    try {
      const lista = await this.api.participantes(cid, sid);
      if (cid === this.cid() && sid === this.sorteoId()) this.remotos.set(lista);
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
      const lista = await this.api.anadirParticipante(this.cid(), this.sorteoId(), nombre);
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
      this.remotos.set(await this.api.borrarParticipante(this.cid(), this.sorteoId(), p.id));
    } catch (e) {
      this.remotos.set(previos ?? null);
      this.toasts.error(errText(e, 'No se pudo borrar el participante.'));
    } finally {
      this.borrando.set(null);
    }
  }

  /** Next number after the highest four-digit ticket already in this sorteo (1 when there are none). */
  private siguienteBoleto(): number {
    let max = 0;
    for (const p of this.remotos() ?? []) if (esBoleto(p.nombre)) max = Math.max(max, Number(p.nombre));
    return Math.min(9998, max + 1);
  }

  protected abrirInyectar(): void {
    if (!this.puede()) return;
    const inicio = this.siguienteBoleto();
    this.inicio.set(inicio);
    this.fin.set(Math.min(9999, inicio + 1));
    this.paso.set('rango');
    this.previo.set(null);
    this.errorComprobar.set(null);
    this.errorInyectar.set(null);
    this.hoja.set(true);
  }

  protected cerrarInyectar(): void {
    if (this.inyectando()) return;
    this.hoja.set(false);
  }

  protected volverRango(): void {
    if (this.inyectando()) return;
    this.paso.set('rango');
    this.errorComprobar.set(null);
    this.errorInyectar.set(null);
  }

  protected async comprobar(): Promise<void> {
    if (this.errorRango() || this.comprobando()) return;
    this.comprobando.set(true);
    this.errorComprobar.set(null);
    try {
      this.previo.set(await this.api.previaInyeccion(this.cid(), this.sorteoId(), this.inicio(), this.fin()));
      this.paso.set('revisar');
    } catch (e) {
      this.errorComprobar.set(errText(e, 'No se pudo comprobar el rango.'));
    } finally {
      this.comprobando.set(false);
    }
  }

  protected async inyectar(): Promise<void> {
    const p = this.previo();
    if (!p?.nuevos.length || this.inyectando()) return;
    this.inyectando.set(true);
    this.errorInyectar.set(null);
    try {
      const r = await this.api.inyectar(this.cid(), this.sorteoId(), p.inicio, p.fin);
      this.remotos.set(r.items);
      const partes = [`${r.insertados} ${r.insertados === 1 ? 'boleto añadido' : 'boletos añadidos'}`];
      if (r.omitidos) partes.push(`${r.omitidos} ya existían`);
      this.toasts.success(partes.join(' · '));
      this.hoja.set(false);
      this.paso.set('rango');
    } catch (e) {
      this.errorInyectar.set(errText(e, 'No se pudieron inyectar los boletos.'));
    } finally {
      this.inyectando.set(false);
    }
  }

  /** Compact list of the existing numbers («0001, 0002, 0003…»), capped. */
  protected listarExistentes(p: PrevioInyeccion): string {
    const max = 8;
    const cabeza = p.existentes.slice(0, max).map((n) => this.formato(n)).join(', ');
    return p.existentes.length > max ? `${cabeza}… y ${p.existentes.length - max} más` : cabeza;
  }

  /** «0200–0249» (runs of consecutive numbers joined; a single number is listed alone). */
  protected rangos(ns: number[]): string {
    const partes: string[] = [];
    let i = 0;
    while (i < ns.length) {
      let j = i;
      while (j + 1 < ns.length && ns[j + 1] === ns[j] + 1) j++;
      partes.push(j > i ? `${this.formato(ns[i])}–${this.formato(ns[j])}` : this.formato(ns[i]));
      i = j + 1;
    }
    return partes.join(', ');
  }
}

function esteSorteo(datos: Record<string, unknown> | undefined, sid: string): boolean {
  const id = datos?.['sorteoId'];
  return typeof id === 'string' && id === sid;
}
