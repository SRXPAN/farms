'use strict';
// Phrases of the subtitles and the narration of the scenes are the same words cut in different places. This finds
// the words of a changed phrase in the script, so an edit goes into the scene it was spoken in.
(() => {
  const TAIL = /[.,!?…;:]+$/;
  const words = text => [...String(text || '').matchAll(/\S+/g)].map(m => ({ raw: m[0], from: m.index, to: m.index + m[0].length,
    key: m[0].toLowerCase().normalize('NFC').replace(/[^\p{L}\p{N}]+/gu, '') })).filter(w => w.key);
  // A dash or another lone sign belongs to the word before it.
  const typed = text => String(text || '').trim().split(/\s+/).reduce((all, raw) => {
    if (all.length && !/[\p{L}\p{N}]/u.test(raw)) all[all.length - 1] += ' ' + raw;
    else if (raw) all.push(raw);
    return all;
  }, []);

  // Returns the new narrations, the numbers of changed scenes and of phrases whose words are not in the script.
  FW.phrasesToScenes = (cues, original, narrations) => {
    const stream = narrations.flatMap((text, scene) => words(text).map(w => ({ ...w, scene })));
    const fits = (list, at) => list.length > 0 && list.every((w, i) => stream[at + i]?.key === w.key);
    // The next phrase starts where the last one ended. Farther on only a phrase that cannot be mistaken is taken.
    const find = (list, from) => {
      if (fits(list, from)) return from;
      const found = stream.map((_, at) => at).filter(at => at > from && fits(list, at));
      return found.length === 1 || (list.length > 2 && found.length) ? found[0] : -1;
    };
    const cuts = [], lost = [];
    let cursor = 0;
    cues.forEach((cue, i) => {
      const changed = cue.text !== original[i], old = words(original[i]), at = cue.spoken === false ? -1 : find(old, cursor);
      if (at < 0) return changed && lost.push(i);
      cursor = at + old.length;
      if (!changed) return;
      const next = typed(cue.text);
      let head = 0, end = 0;
      while (head < old.length && head < next.length && old[head].raw === next[head]) head++;
      while (end < old.length - head && end < next.length - head && old.at(-1 - end).raw === next.at(-1 - end)) end++;
      const text = next.slice(head, next.length - end).join(' '), n = old.length - head - end;
      // Subtitles often drop the sign at the end of a phrase, the voice still needs it.
      const sign = (word, said) => TAIL.test(said) ? '' : TAIL.exec(word.raw)?.[0] || '';
      if (!n) {
        const near = stream[at + Math.max(0, head - 1)];
        const pos = head ? near.to - sign(near, old[head - 1].raw).length : near.from;
        if (text) cuts.push({ scene: near.scene, from: pos, to: pos, text: head ? ' ' + text : text + ' ' });
        return;
      }
      const gone = stream.slice(at + head, at + head + n), last = gone.at(-1);
      for (const scene of new Set(gone.map(w => w.scene))) {
        const part = gone.filter(w => w.scene === scene), first = scene === gone[0].scene;
        const tail = part.at(-1) === last && text && !TAIL.test(text) ? sign(last, old[head + n - 1].raw) : '';
        cuts.push({ scene, from: part[0].from, to: part.at(-1).to, text: first ? text + tail : '' });
      }
    });
    const scenes = narrations.map((text, scene) => {
      const mine = cuts.filter(c => c.scene === scene).sort((a, b) => b.from - a.from);
      if (!mine.length) return text;
      return mine.reduce((all, c) => all.slice(0, c.from) + c.text + all.slice(c.to), text).replace(/[ \t]{2,}/g, ' ').replace(/ +([.,!?…;:])/g, '$1').trim();
    });
    return { scenes, changed: scenes.flatMap((text, i) => text !== narrations[i] ? [i] : []), lost };
  };
})();
