# Partager

## Inviter une personne dans sa famille

Un administrateur ouvre **Réglages**, puis le nom de la famille, et touche **Inviter une personne**.
Le lien vaut 48 heures, sert une seule fois et n'est affiché qu'à ce moment : copiez-le ou envoyez-le
à la personne, et à elle seule. Une invitation en attente peut être retirée.

La personne invitée voit le nom des membres, les catégories, les noms connus et les tiers déjà
utilisés sur des comptes partagés. Elle ne voit **aucun** compte tant qu'un titulaire ne lui donne pas
un droit.

Qui a déjà un compte sur le serveur ouvre le lien, se connecte et touche **Rejoindre la famille**.

## Plusieurs familles

L'administrateur d'une famille peut en créer une autre : **Réglages**, **Nouvelle famille**. Elle s'ouvre vide, avec
les catégories de départ, et il en est seul membre et administrateur.

Dès deux familles, le nom de celle affichée est en haut de chaque écran : le toucher passe de l'une à l'autre.
Le choix est retenu sur l'appareil. Aucune donnée ne passe d'une famille à l'autre, et aucun total ne les réunit.

## Partager un compte

Sur la page du compte, un titulaire touche **Partage** (sous **⋯** sur un téléphone) et choisit le droit de chaque membre.

| Droit | La personne |
| --- | --- |
| Aucun | ne voit pas le compte |
| Solde seul | voit le nom du compte et son solde |
| Lecture | voit aussi toutes les opérations |
| Édition | saisit, modifie et importe |
| Titulaire | gère en plus le compte et les droits |

!!! warning "Tout l'historique"
    La Lecture et les droits au-dessus montrent tout le passé du compte, notes comprises. Les tiers
    utilisés sur ce compte deviennent communs à la famille, pour de bon.

Un virement parti d'un compte privé arrive sur le compte commun avec la mention « compte non
partagé ». Retirer un droit agit tout de suite. Un compte garde toujours au moins un titulaire.

## Administrateurs

Un administrateur invite et retire des membres ; ce rôle ne donne accès à aucun compte. Il peut
nommer un autre administrateur, et abandonner son propre rôle tant qu'il en reste un autre. Il ne peut
pas reprendre ce rôle à quelqu'un sans retirer la personne.

Sous le nom d'un membre, « Accès rétabli par un lien de l'opérateur le … » : voir les
[questions fréquentes](faq.md).

## Quitter ou retirer

Sur la page de la famille, chacun peut **Quitter la famille**, et un administrateur peut **Retirer**
un membre. Ce n'est pas possible tant que la personne est seule titulaire d'un compte ouvert : elle
donne d'abord le droit Titulaire à quelqu'un, ou clôture le compte. Ce refus apprend à l'administrateur qu'un tel compte
existe, même privé, et [rien de plus](vie-privee.md#qui-peut-lire). L'accès cesse tout de suite, les
saisies restent. Un compte clôturé dont la personne est seule titulaire reste le sien : personne ne
le reçoit, et elle le retrouve si elle revient.

Quand une personne est retirée, part ou cesse d'administrer, ses invitations en attente sont
supprimées, et une invitation plus ancienne ne la fait pas revenir. Une personne seule dans sa famille
ne peut pas la quitter : elle peut la supprimer.

## Supprimer la famille

Au bas de la page de la famille, un administrateur peut **Supprimer la famille**. L'écran propose
d'abord l'[export](export.md), dit qui d'autre perd l'accès, puis demande de taper le nom de la
famille.

- La famille devient aussitôt inaccessible à tous. Les autres membres lisent « La famille … a été
  supprimée le … », et rien d'autre.
- Pendant 30 jours, la personne qui héberge peut la rétablir : `talent restore-space IDENTIFIANT`
  (l'identifiant est affiché aux administrateurs). Les invitations en attente ne reviennent pas.
- Ensuite, tout ce qu'elle contenait est effacé du serveur, avec les personnes qui n'avaient pas
  d'autre famille et aucun moyen de se connecter. Les sauvegardes le perdent au plus tard 12 mois
  après cet effacement, avec les réglages fournis.

## Supprimer son compte

Qui n'appartient plus à aucune famille (après l'effacement d'une famille supprimée, par exemple) peut
**Supprimer mon compte** : ses clés d'accès, ses sessions et ses codes sont effacés. Son prénom reste
dans l'historique des autres familles dont elle a fait partie, tant qu'elles existent.
