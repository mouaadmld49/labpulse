import { useI18n } from "../../i18n";

export function RoomsPage() {
  const { t } = useI18n();
  return (
    <>
      <h1 className="text-2xl font-semibold">{t("rooms.title")}</h1>
      <div className="mt-6 rounded-lg border border-dashed border-control px-6 py-16 text-center">
        <h2 className="text-lg font-medium">{t("rooms.empty.title")}</h2>
        <p className="mt-1 text-muted">{t("rooms.empty.text")}</p>
      </div>
    </>
  );
}
