// Typed client for plugins/reports/api/reports.openapi.yaml (`webkit-plugin sync` generates ./schema.d.ts).
import { useMemo } from 'react';
import { createTypedClient, useAuth, type TypedClient } from '@hieunyit/webkit-core';
import type { components, paths } from './schema';

export type ChartType = components['schemas']['ChartType'];
export type WidgetLayout = components['schemas']['WidgetLayout'];
export type Report = components['schemas']['Report'];
export type ReportDefinition = components['schemas']['ReportDefinition'];
export type ReportSource = components['schemas']['ReportSource'];
export type ReportRun = components['schemas']['ReportRun'];
export type SourceResult = components['schemas']['ReportSourceResult'];
export type Dataset = components['schemas']['Dataset'];
export type DatasetQuery = components['schemas']['DatasetQuery'];

export function useReportsApi(): TypedClient<paths> {
  const { api } = useAuth();
  return useMemo(() => createTypedClient<paths>(api), [api]);
}
