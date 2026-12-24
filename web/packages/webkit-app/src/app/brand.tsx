import React, { useEffect, useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ThemeProvider, isHexColor, meetsWCAGAA, useAuth, type BrandConfig } from '@hieunyit/webkit-core';

type ServerBrand = { name?: string; logo?: string; primary?: string };

function safeLogoUrl(raw: string | undefined): string | undefined {
  if (!raw) return undefined;
  const s = raw.trim();
  if (s.startsWith('/') && !s.startsWith('//')) return s;
  if (/^data:image\/(?:png|jpeg|webp|gif|svg\+xml);base64,[A-Za-z0-9+/=]+$/i.test(s)) return s;
  return /^https?:\/\//i.test(s) ? s : undefined;
}

function mergeBrand(base: BrandConfig, server?: ServerBrand | null): BrandConfig {
  if (!server) return base;
  const name = server.name?.trim() || base.name;
  const logo = server.logo === '' ? undefined : (safeLogoUrl(server.logo) ?? base.logo);
  const cand = server.primary?.trim();
  let primaryColor = cand === '' ? undefined : base.primaryColor;
  let primaryForegroundColor = cand === '' ? undefined : base.primaryForegroundColor;
  if (cand && isHexColor(cand)) {
    const fg = base.primaryForegroundColor ?? '#ffffff';
    if (meetsWCAGAA(fg, cand)) {
      primaryColor = cand;
      primaryForegroundColor = fg;
    }
  }
  return { ...base, name, logo, primaryColor, primaryForegroundColor };
}

export function RuntimeThemeProvider({ baseBrand, children }: { baseBrand: BrandConfig; children: React.ReactNode }) {
  const { meta } = useAuth();
  // Đọc cache từ GET /auth/sso/providers khi ở trang công khai (không tự phát request thừa khi đã có phiên).
  const publicSignIn = useQuery<{ brand?: ServerBrand }>({
    queryKey: ['auth', 'sign-in-config'],
    enabled: false,
    queryFn: () => Promise.resolve({}),
  });
  const serverBrand = meta?.brand ?? publicSignIn.data?.brand;
  const effectiveBrand = useMemo(() => mergeBrand(baseBrand, serverBrand), [baseBrand, serverBrand]);
  useEffect(() => {
    if (typeof document !== 'undefined' && effectiveBrand.name) {
      document.title = effectiveBrand.name;
    }
  }, [effectiveBrand.name]);
  return <ThemeProvider brand={effectiveBrand}>{children}</ThemeProvider>;
}
