import { useQuery } from "@tanstack/react-query";
import { create } from "qrcode";
import { Button, LoadError, Loading, NotFoundMessage } from "../../components/ui";
import { useI18n } from "../../i18n";
import { ar } from "../../i18n/ar";
import { fr } from "../../i18n/fr";
import { api, unwrap, type Room } from "../../lib/api";
import { roomsQuery } from "./queries";

/** Three columns of seven labels: the usual 63.5 x 38.1 mm sheets. */
const perSheet = 21;

function QrCode({ text }: { text: string }) {
  // Level M still reads with 15 % of the code dirty or scratched.
  const { modules } = create(text, { errorCorrectionLevel: "M" });
  let path = "";
  for (let y = 0; y < modules.size; y++)
    for (let x = 0; x < modules.size; x++) if (modules.get(y, x)) path += `M${x} ${y}h1v1h-1z`;
  return (
    <svg
      viewBox={`-2 -2 ${modules.size + 4} ${modules.size + 4}`}
      shapeRendering="crispEdges"
      aria-hidden="true"
      className="size-[32mm] shrink-0"
    >
      <path d={path} fill="#000" />
    </svg>
  );
}

export function LabelsPage({ code }: { code: string }) {
  const { t } = useI18n();
  const rooms = useQuery(roomsQuery);
  if (rooms.isPending) return <Loading />;
  if (!rooms.data) return <LoadError error={rooms.error} retry={() => void rooms.refetch()} />;
  const room = rooms.data.find((r) => r.code === code);
  if (!room) return <NotFoundMessage>{t("room.notFound")}</NotFoundMessage>;
  return <Labels room={room} />;
}

function Labels({ room }: { room: Room }) {
  const { t } = useI18n();
  const codes = useQuery({
    queryKey: ["qr-codes", room.id],
    queryFn: async () =>
      (await unwrap(api.GET("/rooms/{id}/qr-codes", { params: { path: { id: room.id } } }))).items,
  });
  if (codes.isPending) return <Loading />;
  if (!codes.data) return <LoadError error={codes.error} retry={() => void codes.refetch()} />;
  const sheets = Array.from({ length: Math.ceil(codes.data.length / perSheet) }, (_, i) =>
    codes.data.slice(i * perSheet, (i + 1) * perSheet),
  );
  const local = codes.data.some((c) =>
    ["localhost", "127.0.0.1", "[::1]"].includes(new URL(c.url).hostname),
  );
  return (
    <>
      <div className="mb-6 space-y-3 print:hidden">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h1 className="text-2xl font-semibold">{t("qr.title", { name: room.name })}</h1>
          {codes.data.length > 0 && <Button onClick={() => window.print()}>{t("qr.print")}</Button>}
        </div>
        {local && (
          <p role="alert" className="rounded-md bg-alert px-3 py-2 font-medium text-on-alert">
            {t("qr.local")}
          </p>
        )}
        <p className="max-w-prose text-muted">{t("qr.help")}</p>
        <p className="max-w-prose text-muted">{t("qr.test")}</p>
        {codes.data.length === 0 && <p className="py-10 text-center">{t("qr.empty")}</p>}
      </div>
      <div
        role="region"
        aria-label={t("qr.title", { name: room.name })}
        tabIndex={0}
        className="overflow-x-auto print:overflow-visible"
      >
        {sheets.map((sheet, i) => (
          <ul
            key={i}
            dir="ltr"
            className="mb-6 grid h-[297mm] w-[210mm] break-after-page grid-cols-[repeat(3,63.5mm)] grid-rows-[repeat(7,38.1mm)] gap-x-[2.5mm] bg-white px-[7.25mm] pt-[15.15mm] text-black last:break-after-auto print:mb-0"
          >
            {sheet.map((c) => (
              <li key={c.url} className="flex items-center gap-[1.5mm] overflow-hidden ps-[1.5mm]">
                <QrCode text={c.url} />
                <div className="min-w-0 leading-tight">
                  <p
                    className="font-semibold break-words"
                    style={{ fontSize: c.label.length > 9 ? "11pt" : "14pt" }}
                  >
                    {c.label}
                  </p>
                  {/* Both languages: the visitor's one is not known. */}
                  <p className="mt-[1.5mm] text-[7.5pt]">{fr["qr.scan"]}</p>
                  <p dir="rtl" lang="ar" className="mt-[1mm] text-end text-[8pt]">
                    {ar["qr.scan"]}
                  </p>
                </div>
              </li>
            ))}
          </ul>
        ))}
      </div>
    </>
  );
}
