import { queryOptions } from "@tanstack/react-query";
import { api, unwrap } from "../../lib/api";

/** What is happening now. Read again when the live stream says so. */
export const alertsQuery = queryOptions({
  queryKey: ["alerts", "open"],
  queryFn: () => unwrap(api.GET("/alerts")),
});
