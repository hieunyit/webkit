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
