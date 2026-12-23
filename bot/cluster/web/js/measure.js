'use strict';

const CLASS_NAME = {
  100: '검사',
  110: '파이터',
  111: '크루세이더',
  112: '히어로',
  120: '페이지',
  121: '나이트',
  122: '팔라딘',
  130: '스피어맨',
  131: '용기사',
  132: '다크나이트',
  200: '매지션',
  210: '위자드(불,독)',
  211: '메이지(불,독)',
  212: '아크메이지(불,독)',
  220: '위자드(얼음,번개)',
  221: '메이지(얼음,번개)',
  222: '아크메이지(얼음,번개)',
  230: '클레릭',
  231: '프리스트',
  232: '비숍',
  300: '아처',
  310: '헌터',
  311: '레인저',
  312: '보우마스터',
  320: '사수',
  321: '저격수',
  322: '신궁',
  400: '로그',
  410: '어쌔신',
  411: '허밋',
  412: '나이트로드',
  420: '시프',
  421: '시프마스터',
  422: '섀도어',
  500: '해적',
  510: '인파이터',
  511: '버커니어',
  512: '바이퍼',
  520: '건슬링거',
  521: '발키리',
  522: '캡틴',
};
const MEASURE_STATE = {
  preparing: ['running', 'PREPARING'],
  running: ['running', 'RUNNING'],
  stopping: ['stopping', 'STOPPING'],
  done: ['passed', 'DONE'],
  failed: ['failed', 'FAILED'],
};
const MEASURER_WORD = {
  working: ['running', '측정 중'],
  idle: ['passed', '대기'],
  failed: ['failed', '실패'],
  lost: ['failed', '끊김'],
};
const TABLE_INTERVAL = 5000;

const Measure = {
  characters: [],
  table: new Map(),
  run: null,
  measurers: [],
  picked: new Set(store.get('fm.dashboard.measure', [])),
  level: null,
  open: null,
  kept: 0,
  reading: false,

  key: c => `${c.class}:${c.level}`,
  live() {
    return !!this.run && this.run.state !== 'done' && this.run.state !== 'failed';
  },
  measuring() {
    return !!this.run && this.run.state === 'running';
  },
  shown() {
    return this.characters.filter(c => this.level === null || c.level === this.level);
  },
  notice(text, bad) {
    const box = $('measure-notice');
    box.hidden = !text;
    box.textContent = text || '';
    box.classList.toggle('bad', !!bad);
  },

  async load() {
    try {
      const { characters, version, table } = await api('/api/measure');
      this.characters = characters;
      this.table = new Map(table.map(c => [this.key(c), c]));
      const known = new Set(characters.map(this.key));
      this.picked = new Set([...this.picked].filter(k => known.has(k)));
      if (!$('measure-version').value) $('measure-version').value = version;
    } catch (error) {
      this.notice(`캐릭터 목록을 읽지 못했습니다: ${error.message}`, true);
    }
    this.renderCharacters();
    if (this.measuring()) await this.readTable();
  },

  async readTable() {
    if (this.reading) return;
    this.reading = true;
    try {
      const report = await api('/api/measure/table');
      this.kept = report.kept || 0;
      report.characters.filter(c => c.runs).forEach(c => this.table.set(this.key(c), c));
      this.renderCharacters();
    } catch {
      // The process that measures is still reading its data; the next look has it.
    } finally {
      this.reading = false;
    }
  },

  update(message) {
    const before = this.run && `${this.run.id} ${this.run.state}`;
    this.run = message.measure;
    this.measurers = message.workers.filter(a => a.job === 'measure');
    this.render();
    if (this.run && before !== `${this.run.id} ${this.run.state}`) {
      if (this.run.state === 'failed') this.notice(this.run.error, true);
      if (S.view === 'measure') this.load();
    }
  },

  pick(keys, on) {
    keys.forEach(k => (on ? this.picked.add(k) : this.picked.delete(k)));
    store.set('fm.dashboard.measure', [...this.picked]);
    this.renderCharacters();
  },

  render() {
    const run = this.run;
    const [cls, word] = run ? MEASURE_STATE[run.state] : ['idle', 'IDLE'];
    $('measure-status').className = `badge ${cls}`;
    $('measure-status').querySelector('span').textContent = word;
    this.tick();

    const here = this.measurers.filter(a => a.state !== 'lost');
    $('measurers-note').textContent = `${here.length}대 · 동시 실행 ${here.reduce((t, a) => t + a.slots, 0)}`;
    $('measurers').innerHTML = this.measurers.length
      ? this.measurers
          .map(a => {
            const [cls, word] = MEASURER_WORD[a.state];
            return `<tr><td class="mono">${esc(a.name)}<span class="sub">${esc(a.host)}</span></td>
<td><span class="pill dot ${cls}">${word}</span>${a.crashes ? ` <span class="pill failed">봇이 죽어 다시 시작 ${a.crashes}회</span>` : ''}${a.fault ? `<pre class="log">${esc(a.fault)}</pre>` : ''}</td>
<td class="num">${a.slots}</td><td class="num">${a.state === 'lost' ? '-' : `${Math.floor(a.seen)}초 전`}</td></tr>`;
          })
          .join('')
      : '<tr><td colspan="4" class="empty">연결된 측정 Agent가 없습니다. <span class="mono">-mode worker -job measure</span>로 띄우세요</td></tr>';
    this.renderButtons();
  },

  renderButtons() {
    const n = this.picked.size;
    const ready = this.measurers.some(a => a.state !== 'lost');
    $('measure-start').textContent = ready ? `${n}개 캐릭터 측정 시작` : '연결된 측정 Agent가 없습니다';
    $('measure-start').disabled = !S.online || !ready || !n || this.live();
    $('measure-stop').disabled = !this.live() || this.run.state === 'stopping';
    const run = this.run;
    $('measure-note').textContent = [
      `선택 ${n}/${this.characters.length}`,
      run && `버전 ${run.version} · 캐릭터 ${run.characters}개 · ${minutes(run.budget_sec * 1000)}`,
      this.kept && `이번에 잰 판 ${this.kept}`,
    ]
      .filter(Boolean)
      .join(' · ');
  },

  renderCharacters() {
    const levels = [...new Set(this.characters.map(c => c.level))].sort((a, b) => a - b);
    $('measure-levels').innerHTML = [
      `<button class="${this.level === null ? 'on' : ''}" data-level="">전체 (${this.characters.length})</button>`,
      ...levels.map(
        l =>
          `<button class="${this.level === l ? 'on' : ''}" data-level="${l}">Lv.${l} (${this.characters.filter(c => c.level === l).length})</button>`,
      ),
    ].join('');

    const exp = w => `${Math.round(w.exp * 3600).toLocaleString('ko-KR')}`;
    const best = ways =>
      ways && ways.length
        ? `${esc(ways[0].ground_name || ways[0].ground)}<span class="sub">시간당 ${exp(ways[0])}</span>`
        : '-';
    const detail = (title, ways) => `<h3>${title}</h3><table><thead><tr><th>사냥터</th><th class="num">시간당 경험치</th>
<th class="num">시간당 메소</th><th class="num">물약 아낌</th><th class="num">판</th><th class="num">사망</th><th>스킬 순서</th></tr></thead><tbody>${ways
      .map(
        w => `<tr><td>${esc(w.ground_name)}<span class="sub">${w.ground}</span></td>
<td class="num">${exp(w)}<span class="sub">±${Math.round(w.off * 3600).toLocaleString('ko-KR')}</span></td>
<td class="num">${Math.round(w.meso * 3600).toLocaleString('ko-KR')}</td><td class="num">${w.refill}</td>
<td class="num">${w.runs}</td><td class="num">${w.died}</td><td class="mono">${esc(w.order)}</td></tr>`,
      )
      .join('')}</tbody></table>`;

    $('measure-characters').innerHTML = this.shown()
      .map(c => {
        const key = this.key(c);
        const t = this.table.get(key);
        const row = `<tr data-character="${key}"><td><span class="box${this.picked.has(key) ? ' on' : ''}" data-pick="${key}"></span></td>
<td>${esc(CLASS_NAME[c.class] || c.class)}<span class="sub">${c.class}</span></td><td class="num">${c.level}</td>
<td class="num">${t ? t.runs : '-'}${t ? `<span class="sub">${t.tried}/${t.ways} 방법</span>` : ''}</td>
<td>${t ? best(t.any) : '-'}</td><td>${t ? best(t.pays) : '-'}</td>
<td>${t && t.runs ? `<span class="pill ${t.settled ? 'passed' : 'stopped'}">${t.settled ? '정해짐' : '재는 중'}</span><span class="sub">버전 ${esc(t.version)}</span>` : '-'}</td></tr>`;
        return t && this.open === key
          ? `${row}<tr><td colspan="7" class="ways">${detail('경험치 순', t.any)}${detail('본전이 되는 곳 중 경험치 순', t.pays)}</td></tr>`
          : row;
      })
      .join('');
    this.renderButtons();
  },

  tick() {
    const run = this.run;
    const end = run && (this.live() ? serverNow() : Date.parse(run.finished_at));
    $('measure-clock').textContent = run ? clock(end - Date.parse(run.started_at)) : '00:00';
  },

  setMinutes(value) {
    const n = Math.max(1, Math.round(Number(value) || 1));
    $('measure-minutes').value = n;
    store.set('fm.dashboard.measure.minutes', n);
  },

  bind() {
    this.setMinutes(store.get('fm.dashboard.measure.minutes', 60));
    $('measure-less').addEventListener('click', () => this.setMinutes(Number($('measure-minutes').value) - 10));
    $('measure-more').addEventListener('click', () => this.setMinutes(Number($('measure-minutes').value) + 10));
    $('measure-minutes').addEventListener('change', e => this.setMinutes(e.target.value));
    $('measure-all').addEventListener('click', () => this.pick(this.shown().map(this.key), true));
    $('measure-none').addEventListener('click', () => this.pick([...this.picked], false));
    $('measure-levels').addEventListener('click', e => {
      const button = e.target.closest('[data-level]');
      if (!button) return;
      this.level = button.dataset.level === '' ? null : Number(button.dataset.level);
      this.renderCharacters();
    });
    $('measure-characters').addEventListener('click', e => {
      const box = e.target.closest('[data-pick]');
      if (box) return this.pick([box.dataset.pick], !this.picked.has(box.dataset.pick));
      const row = e.target.closest('[data-character]');
      if (!row) return;
      this.open = this.open === row.dataset.character ? null : row.dataset.character;
      this.renderCharacters();
    });
    $('measure-start').addEventListener('click', async () => {
      $('measure-start').disabled = true;
      try {
        await api('/api/measure', {
          characters: [...this.picked],
          version: $('measure-version').value.trim(),
          minutes: Number($('measure-minutes').value),
        });
        this.kept = 0;
        this.notice('');
      } catch (error) {
        this.notice(error.message, true);
      }
      this.renderButtons();
    });
    $('measure-stop').addEventListener('click', () =>
      api('/api/measure/stop', {}).catch(error => this.notice(error.message, true)),
    );
    setInterval(() => this.tick(), 1000);
    setInterval(() => {
      if (S.view === 'measure' && this.measuring()) this.readTable();
    }, TABLE_INTERVAL);
  },
};
