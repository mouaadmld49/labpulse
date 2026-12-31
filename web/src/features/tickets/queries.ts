import { queryOptions } from "@tanstack/react-query";
import { api, unwrap } from "../../lib/api";

/** Open tickets that the person may see, the most urgent first. Filters apply in
 * the browser: there are few of them. */
export const openTicketsQuery = queryOptions({
  queryKey: ["tickets", "open"],
  queryFn: async () =>
    (await unwrap(api.GET("/tickets", { params: { query: { status: "open" } } }))).items,
});

export const peopleQuery = queryOptions({
  queryKey: ["people"],
  queryFn: async () => (await unwrap(api.GET("/tickets/people"))).items,
});
