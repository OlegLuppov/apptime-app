Нужно починить баг

## Воспроизведение
Шаги

- Зайти в редактирование профиля, сменить аватар
- Нажать сохранить изменения

Что получаю: Что-то пошло не так. Попробуйте ещё раз. Аватар не изменился
Что ожидаю: Изменения аватара успешно применены.

Стек-трейс ошибки:
_1y0nf-3ochhan._.js:1813  POST http://localhost:8080/files 404 (Not Found)
uploadFile @ _1y0nf-3ochhan._.js:1813
uploadAvatar @ _1y0nf-3ochhan._.js:1855
save @ src_components_1_m811502822d._.js:170
executeDispatch @ 1daa_next_dist_compiled_react-dom_cjs_react-dom-client_development_0mp0cp_t-ezj9.js:10214
runWithFiberInDEV @ 1daa_next_dist_compiled_react-dom_cjs_react-dom-client_development_0mp0cp_t-ezj9.js:777
processDispatchQueue @ 1daa_next_dist_compiled_react-dom_cjs_react-dom-client_development_0mp0cp_t-ezj9.js:10240
(anonymous) @ 1daa_next_dist_compiled_react-dom_cjs_react-dom-client_development_0mp0cp_t-ezj9.js:10518
batchedUpdates$1 @ 1daa_next_dist_compiled_react-dom_cjs_react-dom-client_development_0mp0cp_t-ezj9.js:2066
dispatchEventForPluginEventSystem @ 1daa_next_dist_compiled_react-dom_cjs_react-dom-client_development_0mp0cp_t-ezj9.js:10316
dispatchEvent @ 1daa_next_dist_compiled_react-dom_cjs_react-dom-client_development_0mp0cp_t-ezj9.js:12975
dispatchDiscreteEvent @ 1daa_next_dist_compiled_react-dom_cjs_react-dom-client_development_0mp0cp_t-ezj9.js:12957

