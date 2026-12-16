import { HttpClient } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { firstValueFrom } from 'rxjs';

/** One person with a cash ticket in the in-person draw (raffle …/sorteo/participantes). */
export interface ParticipanteSorteo {
  id: string;
  nombre: string;
  createdAt: string;
}

/** One draw of the in-person raffle (raffle …/sorteo/realizar and …/sorteo/historial). */
export interface ResultadoSorteo {
  id: string;
  participanteId: string;
  participanteNombre: string;
  total: number;
  actor: string;
  createdAt: string;
}

export interface ListaParticipantes {
  items: ParticipanteSorteo[];
  total: number;
}

/** Sorteo presencial API (raffle service): participants and server-side uniform draw. */
@Injectable({ providedIn: 'root' })
export class SorteoApi {
  private readonly http = inject(HttpClient);

  private b(cid: string): string {
    return `/api/admin/competiciones/${cid}/sorteo`;
  }

  async participantes(cid: string): Promise<ParticipanteSorteo[]> {
    return (await firstValueFrom(this.http.get<ListaParticipantes>(`${this.b(cid)}/participantes`))).items ?? [];
  }

  muestra(cid: string, limite: number): Promise<ListaParticipantes> {
    return firstValueFrom(this.http.get<ListaParticipantes>(`${this.b(cid)}/participantes`, { params: { limite } }));
  }

  async anadirParticipante(cid: string, nombre: string): Promise<ParticipanteSorteo[]> {
    return (await firstValueFrom(this.http.post<ListaParticipantes>(`${this.b(cid)}/participantes`, { nombre }))).items ?? [];
  }

  async borrarParticipante(cid: string, id: string): Promise<ParticipanteSorteo[]> {
    return (await firstValueFrom(this.http.delete<ListaParticipantes>(`${this.b(cid)}/participantes/${id}`))).items ?? this.participantes(cid);
  }

  realizarSorteo(cid: string): Promise<ResultadoSorteo> {
    return firstValueFrom(this.http.post<ResultadoSorteo>(`${this.b(cid)}/realizar`, {}));
  }

  async historial(cid: string): Promise<ResultadoSorteo[]> {
    return (await firstValueFrom(this.http.get<{ items: ResultadoSorteo[] | null }>(`${this.b(cid)}/historial`))).items ?? [];
  }
}
