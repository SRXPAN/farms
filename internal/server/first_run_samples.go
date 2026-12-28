package server

import "strings"

// firstRunSamples are the demonstration texts of the wizard. They are written for this program, carry the same terms
// as its code and together with the drawn host need no footage of anybody else.
var firstRunSamples = map[string][2]string{
	"uk": {"Три кроки до спокійного ранку", `Спокійний ранок починається ще з вечора. Перший крок дуже простий: приготуй одяг і сумку заздалегідь. Так зранку не доведеться нічого шукати.
Другий крок: постав склянку води біля ліжка. Випий її одразу, як прокинешся, і відчини вікно. Свіже повітря бадьорить краще за будильник.
Третій крок: перші десять хвилин не бери до рук телефон. Подивися у вікно, потягнися, подумай про одну головну справу на сьогодні.
Спробуй так робити цілий тиждень. А потім розкажи, який крок допоміг тобі найбільше.`},
	"en": {"Three steps to a calm morning", `A calm morning begins the evening before. The first step is very simple: put out your clothes and your bag in advance. Then there is nothing to look for when you wake up.
The second step is a glass of water next to your bed. Drink it as soon as you open your eyes, and open the window. Fresh air wakes you up better than any alarm.
The third step: do not touch your phone for the first ten minutes. Look out of the window, stretch, and think about the one thing that matters today.
Try it for a week. Then tell us which step helped you the most.`},
	"de": {"Drei Schritte zu einem ruhigen Morgen", `Ein ruhiger Morgen beginnt schon am Abend davor. Der erste Schritt ist ganz einfach: Lege deine Kleidung und deine Tasche bereit. Dann musst du am Morgen nichts mehr suchen.
Der zweite Schritt ist ein Glas Wasser neben dem Bett. Trink es gleich nach dem Aufwachen und öffne das Fenster. Frische Luft macht dich besser wach als jeder Wecker.
Der dritte Schritt: Nimm in den ersten zehn Minuten nicht dein Handy in die Hand. Schau aus dem Fenster, streck dich und denk an die eine Sache, die heute wichtig ist.
Probiere es eine Woche lang aus. Und dann erzähl uns, welcher Schritt dir am meisten geholfen hat.`},
	"fr": {"Trois étapes pour un matin calme", `Un matin calme commence déjà la veille au soir. La première étape est très simple : prépare tes vêtements et ton sac à l'avance. Ainsi, tu n'as plus rien à chercher au réveil.
La deuxième étape est un verre d'eau à côté du lit. Bois-le dès que tu ouvres les yeux, puis ouvre la fenêtre. L'air frais te réveille mieux que n'importe quelle alarme.
La troisième étape : ne touche pas à ton téléphone pendant les dix premières minutes. Regarde par la fenêtre, étire-toi et pense à la seule chose qui compte aujourd'hui.
Essaie pendant une semaine. Et raconte-nous quelle étape t'a le plus aidé.`},
	"es": {"Tres pasos para una mañana tranquila", `Una mañana tranquila empieza la noche anterior. El primer paso es muy sencillo: prepara la ropa y la mochila con tiempo. Así no tienes que buscar nada cuando te despiertas.
El segundo paso es un vaso de agua al lado de la cama. Bébelo en cuanto abras los ojos y abre la ventana. El aire fresco te despierta mejor que cualquier alarma.
El tercer paso: no toques el teléfono durante los primeros diez minutos. Mira por la ventana, estírate y piensa en la única cosa que importa hoy.
Prueba durante una semana. Y después cuéntanos qué paso te ha ayudado más.`},
	"pl": {"Trzy kroki do spokojnego poranka", `Spokojny poranek zaczyna się już wieczorem. Pierwszy krok jest bardzo prosty: przygotuj ubranie i torbę wcześniej. Dzięki temu rano nie musisz niczego szukać.
Drugi krok to szklanka wody obok łóżka. Wypij ją od razu po przebudzeniu i otwórz okno. Świeże powietrze budzi lepiej niż każdy budzik.
Trzeci krok: przez pierwsze dziesięć minut nie bierz do ręki telefonu. Popatrz przez okno, przeciągnij się i pomyśl o tej jednej rzeczy, która jest dzisiaj ważna.
Spróbuj tak przez cały tydzień. A potem opowiedz nam, który krok pomógł ci najbardziej.`},
}

func firstRunSample(language string) [2]string {
	lang, _, _ := strings.Cut(strings.ToLower(language), "-")
	return firstRunSamples[lang]
}
