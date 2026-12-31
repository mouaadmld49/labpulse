import { queryOptions } from "@tanstack/react-query";
import { api, unwrap } from "../../lib/api";

/** Every room that the person may see, kept up to date by useLive. */
export const roomsQuery = queryOptions({
  queryKey: ["rooms"],
  queryFn: async () => (await unwrap(api.GET("/rooms"))).items,
});

export const unplacedQuery = queryOptions({
  queryKey: ["unplaced"],
  queryFn: async () => (await unwrap(api.GET("/devices/unplaced"))).items,
  // The live stream only covers computers that have a room.
  refetchInterval: 10_000,
});
