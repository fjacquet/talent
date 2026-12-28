# ADR-018 : les factures QR se lisent sur l'appareil

## Statut

Reportée. La lecture est écrite mais pas livrée : elle attend l'essai de vraies factures photographiées.

## Contexte

Une facture suisse porte un code QR avec le bénéficiaire, le montant et la communication. La recopier à la
main est long et source d'erreurs. Safari, sur iPhone, n'offre pas de lecteur de codes aux pages web.

## Décision

Le navigateur lit l'image avec la bibliothèque `jsqr`, en JavaScript pur, chargée au moment où une image
est choisie. Le texte du code est lu par une fonction de Talent, selon la norme SIX 0200. La facture remplit une
saisie que la personne vérifie et enregistre.

## Conséquences

- Bien : l'image ne quitte pas l'appareil, la lecture marche hors ligne, et la politique CSP ne change pas
  (ADR-007).
- Bien : rien n'est deviné. Un code illisible, un autre code ou une autre monnaie est refusé avec sa raison ;
  un montant absent reste vide.
- La facture ne porte pas d'échéance : la personne choisit la date.
- Moins bien : un PDF n'est pas lu, il faut une capture d'écran. `jsqr` n'a pas eu de version depuis 2021 :
  elle ne reçoit que des pixels, et ce qu'elle rend est contrôlé comme tout texte venu de dehors.

## Alternatives écartées

- Lecteurs en WebAssembly : il faudrait ouvrir la politique CSP.
- `qr` : entretenue, mais elle bute sur la croix suisse au milieu du code. Sur 24 codes dessinés avec la
  croix, elle en lit 1 et `jsqr` 23. Elle reste dans les tests, pour dessiner des codes.
- `parse-spc`, pour le texte : peu utilisée, inchangée depuis 2023.
- Lire l'image sur le serveur : une facture y serait envoyée sans besoin.
