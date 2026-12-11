# G7b - sua loi bao mat auth/sso/me
- H4 SCIM: khong sua/vo hieu/them vao nhom super admin; nhom co role *:manage hoac owner bi tu choi; kiem domain khi doi userName;
  active=false/true deu go binding + thanh vien nhom (audit tung muc, IAM-03). Query moi trong sso/queries/scim.sql. Chua lam: cot source cho users/groups.
- M2 MFA: auth/session.go MFAGate/MFAClear/mfaUserFail; dem theo user (scope mfa_user), 5 loi dau mien phi, sau do tre 30s nhan doi toi 15 phut. Test flow_test cu phai xoa throttle truoc khi dang nhap lai (mo phong cho het tre).
- M3 SSO: auth.MFARequiredFor (DB + super + admin) dung cho callback va confirmLink (confirmLink chuyen sang enrollment neu can).
- L4 xoa webauthn_login sau reauth; L7 throttle chgpw 5/15 phut/user; L8 bucket bcl theo IP + jti dung mot lan (yeu cau jti).
- M-khac thuoc vung (M1, M4-M7, L1-L3, L5, L6) khong thuoc auth/sso/me nen khong sua.
- Test: auth/secrev_g7b_test.go (M2, L7, L4, Reactivate_LinkPath: /reactivate/<token> -> enrollment -> active, don dung 1 lan), sso/secrev_g7b_test.go (H4, M3 x2).
- SECURITY-REVIEW.md da danh dau trang thai.
