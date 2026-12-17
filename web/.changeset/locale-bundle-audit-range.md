---
---

Switching language applies at once and stays across pages (it used to switch back until a reload). English core
strings load on demand, which takes about 5 KB gzip off the initial JS. The audit date range quick picks are one
select, like the dashboard time range. Note for code that calls `createWebkitI18n('en')` directly
(tests, Storybook): English core strings arrive asynchronously, so wait for them (`findBy...`, or
`await i18n.changeLanguage('en')`); `useTranslation().ready` is false until then.
