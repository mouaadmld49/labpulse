import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import type { Device, DeviceDetail, Room } from "./api";

/** The server sends a ping every 15 s: two missing pings mean a lost connection. */
const silence = 40_000;
const retry = 5_000;

/** Applies changed computers to what is displayed. */
export function applyDevices(client: QueryClient, changed: Device[]) {
  const byId = new Map(changed.map((device) => [device.id, device]));
  client.setQueryData<Room[]>(["rooms"], (rooms) =>
    rooms?.map((room) =>
      room.devices.some((device) => byId.has(device.id))
        ? { ...room, devices: room.devices.map((device) => byId.get(device.id) ?? device) }
        : room,
    ),
  );
  for (const device of changed)
    client.setQueryData<DeviceDetail>(["device", device.id], (old) => old && { ...old, ...device });
}

/** Keeps the displayed states up to date. Returns the time of the last news when
 * the connection is lost, or null when everything is fine. */
export function useLive(): Date | null {
  const client = useQueryClient();
  const [lostSince, setLostSince] = useState<Date | null>(null);
  useEffect(() => {
    let source: EventSource;
    let lastNews = new Date();
    let again: ReturnType<typeof setTimeout> | undefined;

    const news = () => {
      lastNews = new Date();
      setLostSince(null);
    };
    const readAgain = () => {
      void client.invalidateQueries({ queryKey: ["rooms"] });
      void client.invalidateQueries({ queryKey: ["device"] });
      void client.invalidateQueries({ queryKey: ["unplaced"] });
    };
    const readAlerts = () => {
      void client.invalidateQueries({ queryKey: ["alerts"] });
      void client.invalidateQueries({ queryKey: ["health"] });
    };
    const readTickets = () => {
      void client.invalidateQueries({ queryKey: ["tickets"] });
      // Repeated breakdowns count in the score.
      void client.invalidateQueries({ queryKey: ["health"] });
    };
    const connect = () => {
      clearTimeout(again);
      again = undefined;
      source = new EventSource("/api/v1/stream");
      // Whatever changed while nobody was listening is read again.
      source.addEventListener("open", () => {
        news();
        readAgain();
        readAlerts();
        readTickets();
        void client.invalidateQueries({ queryKey: ["exams"] });
      });
      source.addEventListener("ping", news);
      source.addEventListener("exams", () => {
        news();
        void client.invalidateQueries({ queryKey: ["exams"] });
      });
      source.addEventListener("tickets", () => {
        news();
        readTickets();
      });
      source.addEventListener("alerts", () => {
        news();
        readAlerts();
      });
      source.addEventListener("structure", () => {
        news();
        readAgain();
      });
      source.addEventListener("devices", (event) => {
        news();
        applyDevices(client, JSON.parse(event.data) as Device[]);
      });
      source.addEventListener("error", () => {
        setLostSince((since) => since ?? lastNews);
        // The browser gives up after a refusal: the session may be over.
        if (source.readyState === EventSource.CLOSED && !again) {
          void client.invalidateQueries({ queryKey: ["session"] });
          again = setTimeout(connect, retry);
        }
      });
    };
    connect();
    const watchdog = setInterval(() => {
      if (Date.now() - lastNews.getTime() > silence && !again) {
        setLostSince((since) => since ?? lastNews);
        source.close();
        connect();
      }
    }, retry);
    return () => {
      clearInterval(watchdog);
      clearTimeout(again);
      source.close();
    };
  }, [client]);
  return lostSince;
}
