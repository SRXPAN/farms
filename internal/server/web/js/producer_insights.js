'use strict';
(() => {
 const { el, row, small, stack, btn, field } = FW;
 const num = n => n == null ? '—' : Number(n.toFixed(3)).toLocaleString('uk-UA');
 const date = ts => new Date(ts).toLocaleDateString('uk-UA');
 const cutoff = input => input.value ? new Date(Math.min(Date.now(), Date.parse(input.value + 'T23:59:59.999Z'))).toISOString() : '';
 FW.producerEffect = async (base, trial) => {
   const d = FW.drawer('Результат експерименту');
   const input = FW.input(null, '', { type: 'date', max: new Date().toISOString().slice(0, 10) });
   const body = stack();
   d.body.append(field('Дата зрізу · UTC', input), body);
   let seq = 0;
   async function load() {
     const token = ++seq;
     d.foot.replaceChildren();
     const path = base + 'effect';
     const view = await FW.get(path + '?' + new URLSearchParams({ trial, at: cutoff(input) }));
     if (token !== seq) return;
     const e = view.result, p = e.protocol, saved = view.decision;
     const unit = {views: 'перегляди', retention: 'відсоткові пункти', subscribers: 'підписники'}[p.metric];
     body.replaceChildren(el('strong', {}, p.hypothesis), small(unit + ' · ' + p.hours + ' год · повних пар ' + e.pairs + ' із ' + p.per_arm),
       el('span', {}, 'Середні у повних парах · A ' + num(e.MeanA) + ' · B ' + num(e.MeanB)),
       el('strong', {}, 'B − A · ' + num(e.Effect)), small('95% парний t-інтервал · ' + num(e.Low) + ' … ' + num(e.High)),
       small('Поріг ' + num(p.minimum) + ' · пропуски A ' + e.missing.A + ', B ' + e.missing.B + ' · відхилення ' + e.deviations),
       el('span', {}, e.reason));
     for (const m of e.members) body.append(small([m.arm + m.number, num(m.value), m.problem, m.publication].filter(Boolean).join(' · ')));
     if (saved.action) body.append(el('strong', {}, {approved:'Схвалено', rejected:'Відхилено', revoked:'Відкликано'}[saved.action]),
       small('Переоцінка · ' + date(saved.review)));
     if (input.value) return;
     if (!view.enabled) body.append(small('Навчання вимкнено в налаштуваннях редактора.'));
     if (e.recommend && view.enabled) {
       body.append(el('strong', {}, 'Наступний план'));
       if (!view.changes?.length) body.append(small('Немає вільних сумісних рядків. Правило обмежене каналом, жанром, тривалістю й метрикою.'));
       for (const c of view.changes || []) body.append(small([c.day,c.channel,c.topic,c.before + ' → ' + c.after].join(' · ')));
     }
     function action(label, name) {
       return btn(label, async () => {
         await FW.send(path, {trial, revision:saved.revision, action:name});
         await load();
       }, null, 'small');
     }
     if (saved.action === 'approved') d.foot.append(action('Відкликати', 'revoked'));
     if (e.final && !saved.action) {
       d.foot.append(action('Відхилити', 'rejected'));
       if (e.recommend && view.enabled) d.foot.append(action('Схвалити правило', 'approved'));
     }
   }
   input.onchange = () => load().catch(e => body.replaceChildren(FW.failure(e,load)));
   await load();
 };
 const usd = n => n == null ? 'невідомо' : n.toLocaleString('uk-UA', {style:'currency',currency:'USD',maximumFractionDigits:6});
 // A signal only offers a topic. The person names and saves it, then the next count of the plan may choose it.
 const candidate = (base, name, added = () => {}) => {
   const note = small('');
   const add = btn('Додати в каталог тем', () => FW.topicForm(() => {
     add.remove();
     added();
     note.textContent = 'Тему додано. Зберіть для неї кадри й перерахуйте план, щоб вона могла туди потрапити.';
   }, name, decodeURIComponent(base.split('/')[1])), 'plus', 'small');
   return row(add, note);
 };
 FW.producerSignals = async base => {
   const list = await FW.get(base + 'signals');
   const d = FW.drawer('Сигнали тем');
   d.body.append(small('Останні 7 діб порівняно з попередніми 7. Мова вказана за налаштуванням бренду. Ці підказки не запускають виробництво.'));
   if (!list.length) d.body.append(el('strong', {}, 'Немає свіжих повторних згадок'),
     small('Перевірте активні стрічки й теми в меті. Окремий сплеск не враховується.'));
   d.body.append(row(btn('Питання й прогалини', async () => {
     const [goal, notes] = await Promise.all([FW.get(base+'goal'),FW.get(base+'memory')]);
     const dialog=FW.drawer('Питання й прогалини');
     const comments=FW.area(null,'',4), titles=FW.area(null,'',4), result=stack();
     const normalize=s=>s.toLowerCase().replace(/[^\p{L}\p{N}]+/gu,' ').trim();
     const labels=new Set([...(goal.goal.topics||[]), ...notes.map(n=>n.query)]);
     const has=(s,label)=>(' '+normalize(s)+' ').includes(' '+normalize(label)+' ');
     dialog.body.append(small('Використовуйте тільки дозволені матеріали. По одному рядку на джерело. Текст залишається у вікні, до моделі й на сервер не надсилається.'),
       field('Запитання аудиторії',comments),field('Публічні заголовки конкурентів',titles),result);
     dialog.foot.append(btn('Зіставити з темами',()=>{
       const unique=(s,questions)=>[...new Set(s.split('\n').filter(l=>!questions||/[?？]/.test(l)).map(normalize))];
       const q=unique(comments.value,true), h=unique(titles.value,false);
       result.replaceChildren();
       for(const label of labels){
         if(!normalize(label)||(goal.goal.exclude||[]).some(x=>has(label,x)))continue;
         const count=q.filter(x=>has(x,label)).length;
         const gap=!notes.some(n=>has(n.query,label))&&h.some(x=>has(x,label));
         if(count>=2||gap)result.append(stack(el('strong',{},label),small([count>=2?'Повторні питання · '+count:'',gap?'Є у конкурентів, немає в каталозі':''].filter(Boolean).join(' · ')), !notes.some(n=>has(n.query,label)) && candidate(base,label,()=>notes.push({query:label}))));
       }
       if(!result.children.length)result.append(small('Немає збігів із темами мети чи каталогу.'));
     },null,'primary'));
   },null,'small')));
   for (const s of list) d.body.append(stack(el('strong', {}, s.topic),
     small([s.region,s.language,s.sources.join(', ')].join(' · ')),
     el('span', {}, 'Згадки ' + s.base + ' → ' + s.recent + ' · зміна ' + (s.recent-s.base)),
     small('Остання згадка ' + date(s.last) + ' · актуально до ' + date(s.expires)),
     s.questions >= 2 && small('Питання в публічних матеріалах · ' + s.questions),
     small(s.gap ? 'Теми ще немає в каталозі. Перевірте джерела перед додаванням.' : 'Тема вже є в каталозі. Перевірте новий ракурс.'),
     s.gap && candidate(base, s.topic)));
 };
 FW.producerMoney = async base => {
   const d = FW.drawer('Економіка');
   const month = FW.input(null, new Date().toISOString().slice(0,7), {type:'month'});
   const content = stack();
   d.body.append(field('Місяць обліку · UTC', month), content);
   let seq=0;
   async function load() {
     const token=++seq;
     const report = await FW.get(base+'economy?month='+encodeURIComponent(month.value));
     if (token!==seq) return;
     content.replaceChildren(small('USD · API за датою виклику, надходження за датою операції. Бюджет чинної мети ' + usd(report.BudgetCents/100)),
       small('Залишок витрат каналу розподілено порівну між прийнятими опублікованими відео місяця. Квоти нижче — поточний перегляд GeoROI без застосування.'));
     if (report.Unallocated) content.append(small('В обліку ферми є нерозподілені суми або невідомі ціни.'));
     if (!report.Accounts?.length) content.append(small('У цьому місяці немає каналів для звіту.'));
     for (const a of report.Accounts || []) {
       const card=stack(el('strong', {}, a.Channel),
         small('Підтверджено ' + usd(a.Confirmed/100) + ' · Очікується ' + usd(a.Pending/100)),
         small('Повернення ' + usd(a.Refunds/100) + ' · Платформа ' + usd(a.Payout/100)),
         small('Прямі витрати ' + usd(a.Direct/1e6) + ' · Спільні ' + usd(a.Shared/1e6)),
         !a.CostKnown && small('Неповна атрибуція, тарифи або синхронізація. Показано відомі суми.'),
         el('span', {}, 'Добова квота ' + a.Current + ' → ' + a.Proposed), small(a.Restriction));
       for (const v of a.Videos||[]) card.append(stack(small(v.ID + ' · прямі ' + usd(v.Direct/1e6) + ' · частка ' + usd(v.Shared/1e6)),
         small(v.Profit==null ? 'Прибуток невідомий. Перевірте атрибуцію та виплати.' : 'Прибуток за обліком ' + usd(v.Profit/1e6))));
       content.append(card);
     }
   }
   month.onchange=()=>load().catch(e=>content.replaceChildren(FW.failure(e,load)));
   await load();
 };
 const weekCard = (title,w) => stack(el('strong', {}, title + ' · ' + w.Start + ' — ' + w.End),
   small(w.Timezone + ' · втручань у план ' + w.Interventions + ' · хвилин власника ' + (w.Minutes ?? 'не внесено')),
   el('span', {}, 'Схвалено ' + w.Accepted + ' із ' + w.Planned + ' · опубліковано за планом ' + w.Delivered),
   small('Скасовано ' + w.Cancelled + ' · помилки ' + w.Failed + ' · повторні виходи ' + w.Duplicates),
   small('Витрати API бренду ' + usd(w.CostMicro/1e6) + ' · без ціни ' + w.Unknown),
   small('Виміри за 24 год · ' + w.Measured + ' із ' + w.Posted + ' публікацій бренду'),
   small(({views:'Перегляди',retention:'Утримання, %',subscribers:'Приріст підписників',profit:'Прибуток'})[w.Metric] + ' · середнє ' + num(w.Mean)));
 FW.producerWeek = async base => {
   const d=FW.drawer('Тижневий звіт');
   const path=base+'week', input=FW.input(null,'',{type:'date',max:new Date().toISOString().slice(0,10)});
   const body=stack();
   d.body.append(field('Станом на кінець дня UTC',input),body);
   const modes={observe:'Спостереження',manual:'Ручне схвалення',off:'Вимкнено'};
   let seq=0;
   async function load(){
     const token=++seq;
     d.foot.replaceChildren();
     const v=await FW.get(path+'?at='+encodeURIComponent(cutoff(input)));
     if(token!==seq)return;
     body.replaceChildren(el('strong',{},modes[v.Mode]+(v.Since?' · з '+date(v.Since):'')),
       weekCard('Завершений тиждень',v.Week),el('span',{},v.Week.Suggestion),
       weekCard('Попередній',v.Previous));
     if(v.Baseline)body.append(weekCard('До спостереження',v.Baseline));
     if(input.value)return;
     const save=async data=>{await FW.send(path,{revision:v.Revision,...data});await load();};
     const minutes=FW.number('minutes',v.Week.Minutes??'',0,10080,{required:false});
     body.append(field('Витрачений час за завершений тиждень, хв',minutes),row(
       btn('Зберегти час',()=>{
         if(!minutes.reportValidity())return;
         const raw=minutes.value.trim();
         if(raw==='')return save({clear_minutes:true});
         return save({minutes:Number(raw)});
       },null,'small'),
       v.Week.Minutes!=null && btn('Очистити час',()=>save({clear_minutes:true}),null,'small ghost')),
       small('Порожнє поле означає «не внесено» і не перетворюється на нуль. Спостереження блокує схвалення та запуск. Вимкнення також зупиняє зміни плану.'));
     for(const [mode,label] of Object.entries(modes))if(mode!==v.Mode)d.foot.append(btn(mode==='off'?'Вимкнути продюсера':label,()=>save({mode}),null,'small'));
     const sub=await FW.get(base+'digest');
     if(token!==seq)return;
     body.append(small('Telegram · один бренд, особистий чат. Звіт містить кількість відео, витрати API й посилання на цей ПК. Потрібні ввімкнені дайджести, ручний режим і вимкнена тиша.'));
     if(sub.ready)body.append(row(btn(sub.enabled?'Відписатися від тижневого звіту':'Отримувати тижневий звіт у Telegram',async()=>{
       await FW.send(base+'digest',{enabled:!sub.enabled},null,'PUT');
       await load();
     },null,'small')));
     else body.append(small('Для підписки підтвердьте тестове повідомлення в налаштуваннях Telegram.'));
   }
   input.onchange=()=>load().catch(e=>body.replaceChildren(FW.failure(e,load)));
   await load();
 };
})();
