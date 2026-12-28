# ADR-018 : les factures QR se lisent sur l'appareil

## Statut

Acceptée.

## Contexte

Une facture suisse porte un code QR avec le bénéficiaire, le montant et la communication. La recopier à la
main est long et source d'erreurs. Safari, sur iPhone, n'offre pas de lecteur de codes aux pages web.

## Décision

Le navigateur lit l'image avec la bibliothèque `qr`, en JavaScript pur, chargée au moment où une image est
choisie. Le texte du code est lu par une fonction de Talent, selon la norme SIX 0200. La facture remplit une
saisie que la personne vérifie et enregistre.

## Conséquences

- Bien : l'image ne quitte pas l'appareil, la lecture marche hors ligne, et la politique CSP ne change pas
  (ADR-007).
- Bien : rien n'est deviné. Un code illisible, un autre code ou une autre monnaie est refusé avec sa raison ;
  un montant absent reste vide.
- La facture ne porte pas d'échéance : la personne choisit la date.
- Moins bien : un PDF n'est pas lu, il faut une capture d'écran ; une dépendance de plus.

## Alternatives écartées

- Lecteurs en WebAssembly : il faudrait ouvrir la politique CSP.
- `jsqr` : sa dernière version date de 2021.
- `parse-spc`, pour le texte : peu utilisée, inchangée depuis 2023.
- Lire l'image sur le serveur : une facture y serait envoyée sans besoin.
