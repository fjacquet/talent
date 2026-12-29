# ADR-018 : les factures QR se lisent sur l'appareil

## Statut

Acceptée le 29 décembre 2026, avec la version 0.10. Une première version, reportée, lisait seulement des images, avec
`jsqr`. Elle n'a jamais été livrée.

## Contexte

Une facture suisse porte un code QR avec le bénéficiaire, le montant et la communication. La recopier à la
main est long et source d'erreurs. Elle arrive souvent en PDF, et la même page peut porter d'autres codes : TWINT, un
lien web. Safari, sur iPhone, n'offre pas de lecteur de codes aux pages web.

## Décision

Le navigateur ouvre le PDF avec `pdfjs-dist` et lit tous les codes de toutes les pages avec `zxing-wasm`. Seuls ceux
qui suivent la norme SIX 0200 sont gardés, lus par une fonction de Talent. La facture remplit une saisie que la
personne vérifie et enregistre. La politique de contenu (CSP) autorise `'wasm-unsafe-eval'` pour les scripts : compiler
du WebAssembly venu de Talent, et rien d'autre ; `eval` reste interdit.

## Conséquences

- Bien : la facture ne quitte pas l'appareil.
- Bien : rien n'est deviné. Un fichier sans facture est refusé avec sa raison, un montant absent reste vide, et la
  date de paiement, que le code ne donne pas, est demandée.
- Bien : les deux bibliothèques sont entretenues. Un PDF piégé est lu dans un worker, sans ses scripts, avec 20 Mo et
  50 pages au plus.
- Moins bien : environ 2,7 Mo à télécharger la première fois. Ils ne sont ni dans l'installation ni chargés sans
  usage ; l'application installée les garde ensuite pour servir sans réseau.
- Moins bien : la politique de contenu est un peu plus ouverte qu'avant (ADR-007).

## Alternatives écartées

Essai sur trois vraies factures, chacune dans douze états simulés (nette, penchée, floue, sombre, de loin…) :

- `jsqr` : 16 images lues sur 36, contre 32 pour `zxing-wasm`. Un seul code par image, et pas de version depuis 2021.
- `qr` : 16 sur 36. Elle reste dans les tests, pour dessiner des codes.
- `@zxing/library`, la même famille en JavaScript : 15 sur 36.
- Lire sur le serveur : la facture y serait envoyée sans besoin.
