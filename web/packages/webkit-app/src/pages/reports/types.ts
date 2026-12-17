import { useAuth, type components } from '@hieunyit/webkit-core';

export type ChartType = components['schemas']['ChartType'];
export type WidgetLayout = components['schemas']['WidgetLayout'];
export type Report = components['schemas']['Report'];
export type ReportDefinition = components['schemas']['ReportDefinition'];
export type ReportSource = components['schemas']['ReportSource'];
export type ReportRun = components['schemas']['ReportRun'];
export type SourceResult = components['schemas']['ReportSourceResult'];
export type Dataset = components['schemas']['Dataset'];
export type DatasetQuery = components['schemas']['DatasetQuery'];

/** Core API owns the reporting contract and its typed client. */
export function useReportsApi() {
  return useAuth().api;
}

/** Display labels of the dimension values of a dataset (Dataset.dimensions[].value_labels), by column then value. */
export function datasetValueLabels(dataset: Dataset | undefined, lang: 'vi' | 'en'): Record<string, Record<string, string>> {
  return Object.fromEntries(
    (dataset?.dimensions ?? [])
      .filter((d) => d.value_labels)
      .map((d) => [d.name, Object.fromEntries(Object.entries(d.value_labels ?? {}).map(([v, l]) => [v, l[lang] || v]))]),
  );
}

/**
 * Name and description of a report as shown: a built-in dashboard (no owner, seeded in English) uses the translation
 * of its id in the reports bundle (`builtinReports.<id>`), any other report its own text.
 */
export function reportText(
  report: Pick<Report, 'id' | 'name' | 'description' | 'is_builtin'>,
  t: (key: string) => string,
  exists: (key: string) => boolean,
): { name: string; description: string } {
  const key = `builtinReports.${report.id}`;
  if (report.is_builtin && exists(`${key}.name`)) return { name: t(`${key}.name`), description: t(`${key}.description`) };
  return { name: report.name, description: report.description ?? '' };
}
