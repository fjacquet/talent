# Contrôler un compte avec la banque

Une fois par mois, vérifiez que Talent et la banque disent la même chose. Il faut le droit
d'édition sur le compte.

La page [À faire](utiliser.md) signale le dernier mois entier s'il a des opérations faites après votre dernier contrôle, sur un
compte déjà contrôlé une fois ou alimenté par des fichiers, et les lignes de banque à relier.

Un [compte de titres](titres.md) n'a pas ce contrôle : sa banque montre une valeur, titres compris, et non le
solde de son argent. L'écart obtenu n'aurait rien dit, et un ajustement aurait inventé de l'argent. Ses lignes
de banque se relient comme les autres. Un relevé déjà commencé ou validé sur un tel compte reste
accessible depuis sa page, pour l'abandonner ou le déverrouiller.

## Faire le contrôle

1. Ouvrez le compte, puis **Contrôler avec la banque**. Ou passez par **Banque > Contrôler** : l'écran liste
   les comptes que vous pouvez contrôler, ceux dont le mois attend en premier.
2. Indiquez la date de fin du relevé et le solde final écrit par la banque. Après un import, Talent
   propose les deux : vérifiez-les.
3. Cochez les opérations qui figurent sur le relevé. Celles qui viennent de la banque sont déjà
   cochées. Vos coches sont enregistrées : vous pouvez vous arrêter et reprendre plus tard.
4. Regardez l'**écart avec la banque**. Le solde initial plus les opérations cochées doit donner le solde
   final. Le solde initial est celui du relevé précédent ; la première fois, le solde de départ du compte.
5. À zéro, touchez **Valider le relevé**.

Si l'écart reste, cherchez d'abord l'opération oubliée ou saisie deux fois. En dernier recours,
**Créer un ajustement** ajoute une opération « Ajustement de solde », visible comme les autres.
Talent ne le fait jamais sans vous.

La validation est refusée tant qu'une ligne de la banque de la période n'est pas entièrement reliée
à des opérations, ou qu'une opération cochée n'est reliée qu'en partie.

## Sur un ordinateur

Dès que la fenêtre est assez large, le relevé montre la banque à gauche et Talent à droite. Le solde
initial, le total coché, le solde final, l'écart et **Valider le relevé** restent en haut.

- À gauche, les lignes à relier sont les premières. Pointez une ligne : ses opérations sont mises en
  évidence à droite ; pointez une opération : sa ligne l'est à gauche.
- Choisissez une ligne à relier : les opérations probables (même montant, à trois jours près, les
  prévues aussi) s'affichent en tête à droite, avec **Relier**. **Relier autrement** ouvre
  la page de la ligne, pour plusieurs opérations ou un montant différent.
- Au clavier : haut et bas parcourent un côté, gauche et droite en changent, **Espace** coche une
  opération, **Entrée** relie la ligne à une opération probable, puis passe à la ligne suivante. Sur une autre
  opération, elle ouvre **Relier autrement** avec les deux choisies : rien n'est relié sans que vous l'ayez vu.

## Les lignes à relier

Une ligne de la banque qui n'est pas entièrement reliée apparaît dans **Lignes à relier**, depuis le compte
(« 3 lignes de banque à relier ») ou depuis le relevé qu'elle bloque. **Banque > Lignes à relier** liste les
comptes qui en ont. Pour chacune :

- **Relier** : choisissez une ou plusieurs opérations. Le reste à relier s'affiche à mesure. Une
  opération peut aussi recevoir plusieurs lignes, l'une après l'autre.
- **Montant différent** : répartissez la ligne, corrigez l'opération au montant de la banque, ou
  ajoutez une ligne pour l'écart (des frais, par exemple). L'écran dit de combien le solde change.
- **Créer l'opération** : si vous ne l'aviez pas saisie.

Dans le détail d'une opération reliée :

- **Détacher de la banque** retire tous ses liens. Elle redevient une saisie ordinaire, et ses lignes
  redeviennent à relier. C'est nécessaire avant de la supprimer, de l'annuler ou d'en changer le montant.
- **Séparer en deux** répartit ses lignes sur deux opérations, par exemple quand un paiement tombe sur
  deux relevés. Aucun solde ne change. Un côté de virement ne se sépare pas : rompez d'abord le lien.

Tout cela se défait avec **Défaire**, sauf sur une opération verrouillée ou un compte clôturé.

## Espèces

Pour un compte « Espèces » ou « Bien », il n'y a pas de relevé : comptez l'argent, indiquez la date et le solde
constaté. Toutes les opérations sont déjà cochées ; un ajustement comble l'écart.

## Ce qui est verrouillé ensuite

- Le montant, le compte et les dates des opérations validées ne changent plus. La catégorie, le
  tiers et la note restent modifiables.
- Aucune opération avec une date comptable dans une période vérifiée, ou avant la première, ne peut être
  ajoutée. Une
  dépense saisie après coup, sans date comptable, est acceptée : elle attend le relevé suivant.
- Le solde de départ du compte ne change plus.
- Un compte avec un relevé validé ne se supprime qu'avec **Supprimer aussi tout ce qu'il contient**, qui efface
  aussi ses relevés.

## Corriger un relevé validé

Un titulaire du compte peut **déverrouiller** le relevé le plus récent. Il redevient un brouillon :
corrigez, puis validez à nouveau. Pour un relevé plus ancien, déverrouillez d'abord les suivants et
abandonnez le brouillon ouvert.

## Il manque un relevé

Si votre fichier ne commence pas au solde du dernier relevé validé, Talent le signale : importez la
période manquante avant de continuer.
