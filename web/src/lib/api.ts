import createClient from "openapi-fetch";
import type { components, paths } from "./api.gen";

export type User = components["schemas"]["User"];
export type Role = components["schemas"]["Role"];
export type Alert = components["schemas"]["Alert"];
export type AlertRule = components["schemas"]["AlertRule"];
export type Incident = components["schemas"]["Incident"];
export type Ticket = components["schemas"]["Ticket"];
export type TicketDetail = components["schemas"]["TicketDetail"];
export type TicketKind = components["schemas"]["TicketKind"];
export type Device = components["schemas"]["Device"];
export type DeviceDetail = components["schemas"]["DeviceDetail"];
export type DeviceState = components["schemas"]["DeviceState"];
export type Exam = components["schemas"]["Exam"];
export type ExamCheck = components["schemas"]["ExamCheck"];
export type Report = components["schemas"]["Report"];
export type HistoryPoint = components["schemas"]["HistoryPoint"];
export type Room = components["schemas"]["Room"];
export type Session = components["schemas"]["Session"];

export const roles: readonly Role[] = ["admin", "manager", "technician", "direction"];

export const api = createClient<paths>({ baseUrl: "/api/v1" });

/** Failed request. `code` is the stable identifier of the Problem Details body. */
export class ApiError extends Error {
  constructor(readonly code: string) {
    super(code);
  }
}

export const errorCode = (error: unknown) => (error instanceof ApiError ? error.code : "unknown");

/** Returns the data of a response, or throws an ApiError. */
export async function unwrap<T>(
  request: Promise<{ data?: T; error?: unknown; response: Response }>,
): Promise<T> {
  let result;
  try {
    result = await request;
  } catch {
    throw new ApiError("network");
  }
  if (!result.response.ok) {
    const problem = result.error as { code?: unknown } | undefined;
    // A bad gateway comes from Caddy, when the server behind it is stopped.
    const fallback = result.response.status >= 502 ? "network" : "unknown";
    throw new ApiError(typeof problem?.code === "string" ? problem.code : fallback);
  }
  return result.data as T;
}
