import React, { useState } from 'react';
import { describe, expect, it } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import { useForm } from 'react-hook-form';
import { ApiError, createWebkitI18n } from '@hieunyit/webkit-core';
import { ErrorState } from './components/DataStates';
import { FormErrorSummary, applyProblemErrorsToForm } from './components/Form';

const problem = (status: number, p: Record<string, unknown>) =>
  new ApiError({ status, problem: { type: 'about:blank', title: 'English title', status, request_id: 'r-1', ...p } as never });

function withI18n(ui: React.ReactElement, lng: 'vi' | 'en' = 'vi') {
  const i18n = createWebkitI18n(lng);
  void i18n.changeLanguage(lng);
  return render(<I18nextProvider i18n={i18n}>{ui}</I18nextProvider>);
}

describe('O2: ErrorState hiển thị theo code', () => {
  it('TestO_D_ErrorState_localizedPrimaryEnglishDetailSecondary', () => {
    withI18n(<ErrorState error={problem(409, { code: 'idp_managed', detail: 'Managed by SCIM' })} />);
    expect(screen.getByText('Dữ liệu do nhà cung cấp danh tính (IdP/SCIM) quản lý nên không sửa được ở đây.')).toBeInTheDocument();
    const detail = screen.getByTestId('wk-error-detail');
    expect(detail).toHaveTextContent('Managed by SCIM');
    expect(detail).toHaveAttribute('lang', 'en');
  });

  it('TestO_D_ErrorState_networkError', async () => {
    const net = new ApiError({
      status: 0,
      isNetworkError: true,
      problem: { type: 'about:blank', title: 'Network error', status: 0, code: 'network_error', detail: 'Failed to fetch' },
    });
    withI18n(<ErrorState error={net} />, 'en');
    // English core strings load on demand (webkit-core i18n).
    expect(await screen.findByText('Cannot reach the server. Check your connection and try again.')).toBeInTheDocument();
    expect(screen.queryByText('Network error')).not.toBeInTheDocument();
  });
});

describe('O2: lỗi trường theo errors[].code + pointer/parameter', () => {
  function F({ err, known }: { err: unknown; known?: string[] }) {
    const form = useForm<{ password: string; name: string }>({ defaultValues: { password: '', name: '' } });
    const [summary, setSummary] = useState<string[]>([]);
    return (
      <div>
        <FormErrorSummary errors={summary} />
        <span data-testid="pw-err">{form.formState.errors.password?.message}</span>
        <button type="button" onClick={() => setSummary(applyProblemErrorsToForm(err, form.setError, known))}>
          go
        </button>
      </div>
    );
  }

  it('TestO_D_Form_pointerParameterAndRoot', async () => {
    const err = problem(422, {
      code: 'validation_failed',
      detail: 'Validation failed',
      errors: [
        { pointer: '/password', code: 'weak_password', message: 'password is too weak' },
        { parameter: 'q', code: 'too_short', message: 'q must be at least 2 characters' },
        { pointer: '', code: 'brand_new_code', message: 'English root error' },
      ],
    });
    withI18n(<F err={err} known={['name', 'password']} />);
    fireEvent.click(screen.getByText('go'));
    expect(await screen.findByText('q: Quá ngắn.')).toBeInTheDocument();
    expect(screen.getByTestId('pw-err')).toHaveTextContent('Mật khẩu quá yếu.');
    expect(screen.getByText('Giá trị không hợp lệ.')).toBeInTheDocument();
    expect(screen.queryByText(/English root error|password is too weak/)).not.toBeInTheDocument();
  });

  it('TestO_D_Form_noFieldErrorsUsesProblemCode', async () => {
    withI18n(<F err={problem(409, { code: 'already_exists', detail: 'Email already exists' })} />);
    fireEvent.click(screen.getByText('go'));
    expect(await screen.findByText('Đã tồn tại một mục trùng.')).toBeInTheDocument();
    expect(screen.queryByText('Email already exists')).not.toBeInTheDocument();
  });
});
